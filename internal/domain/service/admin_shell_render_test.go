package service

import (
	"html/template"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestAdminShellIgnoresSiteTheme - admin pages use the admin shell's own
// header and footer: no theme stylesheets, no theme footer scripts, even
// with a site theme active; only the site's icon (the theme's favicon
// here).
func TestAdminShellIgnoresSiteTheme(t *testing.T) {
	zzChdirToProjectRoot(t)
	zzUseFixtureTheme(t)
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse("admin/modules/index.html", []string{"admin", "modules", "index.html"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse("admin/modules/index.html", nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	data := map[string]any{"isAdmin": true, "siteName": "Example", "pendingPeopleCount": 0, "pageSEO": map[string]any{"Title": "Modules"}}
	if err := set.ExecuteTemplate(&buf, "index.html", data); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, unwanted := range []string{"/themes/fixture/css/", "fixture-header"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("admin page contains %q", unwanted)
		}
	}
	for _, want := range []string{`class="admin-shell"`, `<a href="/admin" class="admin-brand">`, "Example", `id="admin-sidebar"`, `class="admin-topbar"`,
		`<link rel="icon" href="/static/themes/fixture/favicon.ico" type="image/x-icon">`} {
		if !strings.Contains(out, want) {
			t.Errorf("admin page lacks %q", want)
		}
	}
}

// TestAdminShellSidebar - the menu as its user left it
// (interfaces/admin_sidebar.go): its width on the page; collapsed - the
// class, the page's section marked but not open (its pages would show
// beside the menu), a dot on a section where something waits, the button
// expanding it. The sections' icons either way.
func TestAdminShellSidebar(t *testing.T) {
	zzChdirToProjectRoot(t)
	zzUseFixtureTheme(t)
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse("admin/modules/index.html", []string{"admin", "modules", "index.html"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse("admin/modules/index.html", nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	render := func(sidebar map[string]any) string {
		t.Helper()
		menu := []entity.AdminMenuSection{
			{Label: "Overview", Path: "/admin", Icon: "overview"},
			{Label: "Content", Icon: "content", Items: []entity.AdminMenuItem{{Label: "Comments", Path: "/admin/content/comment", Count: 3}}},
			{Label: "Reports", Icon: "reports", Items: []entity.AdminMenuItem{{Label: "Status report", Path: "/admin/reports/status"}}},
		}
		data := map[string]any{"isAdmin": true, "siteName": "Example", "pendingPeopleCount": 0, "pageSEO": map[string]any{"Title": "Status"},
			"adminMenu": menu, "adminSection": menu[2], "adminItem": menu[2].Items[0], "adminSidebar": sidebar}
		var buf strings.Builder
		if err := set.ExecuteTemplate(&buf, "index.html", data); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	out := render(map[string]any{"Width": 280, "Collapsed": false})
	for _, want := range []string{`<body class="admin-shell" style="--admin-sidebar-width: 280px">`, `class="admin-nav-icon"`,
		`<span class="admin-nav-label">Overview</span>`, `<details class="admin-nav-section is-current" open>`,
		`aria-expanded="true"`, `<span class="admin-nav-label">Collapse the menu</span>`, `aria-valuenow="280"`} {
		if !strings.Contains(out, want) {
			t.Errorf("expanded menu lacks %q", want)
		}
	}

	out = render(map[string]any{"Width": 0, "Collapsed": true})
	for _, want := range []string{`<body class="admin-shell admin-sidebar-collapsed">`, `<details class="admin-nav-section is-current">`,
		`<span class="admin-nav-dot"></span>`, `aria-expanded="false"`, `<span class="admin-nav-label">Expand the menu</span>`, `aria-valuenow="64"`} {
		if !strings.Contains(out, want) {
			t.Errorf("collapsed menu lacks %q", want)
		}
	}
	if strings.Count(out, `class="admin-nav-dot"`) != 1 {
		t.Error("a dot on a section where nothing waits")
	}
}

// TestAdminShellSearch - the admin's search: the button and the dialog
// for who has the menu; each page of the menu carries its words - its
// English label and keywords (admin.js finds it by them too).
func TestAdminShellSearch(t *testing.T) {
	zzChdirToProjectRoot(t)
	zzUseFixtureTheme(t)
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse("admin/modules/index.html", []string{"admin", "modules", "index.html"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse("admin/modules/index.html", nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	render := func(data map[string]any) string {
		t.Helper()
		data["pendingPeopleCount"], data["pageSEO"] = 0, map[string]any{"Title": "Modules"}
		var buf strings.Builder
		if err := set.ExecuteTemplate(&buf, "index.html", data); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	menu := []entity.AdminMenuSection{
		{Label: "Modules", Path: "/admin/config/modules", Icon: "modules", Keywords: "extensions, plugins"},
		{Label: "Configuration", Icon: "configuration", Items: []entity.AdminMenuItem{
			{Label: "Mail", Path: "/admin/config/mail", Group: "Site", Keywords: "SMTP, sender"},
			{Label: "Feeds", Path: "/admin/config/feeds"},
		}},
	}
	out := render(map[string]any{"isAdmin": true, "adminMenu": menu})
	for _, want := range []string{`class="admin-nav-link admin-search-open"`, `<dialog class="admin-search" id="admin-search"`,
		`data-search-label="Modules" data-search-words="extensions, plugins, extensions, plugins"`, `data-search-label="Mail" data-search-words="SMTP, sender, SMTP, sender"`,
		`data-search-label="Feeds">`} {
		if !strings.Contains(out, want) {
			t.Errorf("admin page lacks %q", want)
		}
	}
	if out := render(map[string]any{"canEditNodeSettings": true}); strings.Contains(out, "admin-search") {
		t.Error("the search for a user without the admin menu")
	}
}
