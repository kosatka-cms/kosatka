package service

import (
	"html/template"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// zzAdminShell - an admin page (the Modules page) with its shell, the
// fixture's theme active.
func zzAdminShell(t *testing.T) *template.Template {
	t.Helper()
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
	return set
}

// TestAdminShellIgnoresSiteTheme - admin pages use the admin shell's own
// header and footer: no theme stylesheets, no theme footer scripts, even
// with a site theme active; only the site's icon (the theme's favicon
// here).
func TestAdminShellIgnoresSiteTheme(t *testing.T) {
	set := zzAdminShell(t)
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
	set := zzAdminShell(t)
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
	set := zzAdminShell(t)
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

// TestAdminShellTabs - the page of a tab of the menu's item: the item's
// name as the title, the tabs with the page's one marked, the breadcrumbs
// ending with the item; in the menu - the item alone, its tabs for the
// search only. A page of no tab has none of it.
func TestAdminShellTabs(t *testing.T) {
	set := zzAdminShell(t)
	item, _ := entity.AdminMenuWithTabs(entity.AdminMenuItem{Label: "Import and export", Group: "Site"}, []entity.AdminMenuItem{
		{Label: "CSV import", Path: "/admin/config/import/csv", Count: 2, Keywords: "Excel"}, {Label: "CSV export", Path: "/admin/config/export/csv"}})
	menu := []entity.AdminMenuSection{{Label: "Configuration", Icon: "configuration", Items: []entity.AdminMenuItem{item}}}
	render := func(path string) string {
		t.Helper()
		data := map[string]any{"isAdmin": true, "pendingPeopleCount": 0, "pageSEO": map[string]any{"Title": "x"}, "title": "Export to CSV",
			"adminMenu": menu, "adminSection": menu[0], "adminItem": item, "currentPath": path}
		if tab := entity.AdminMenuTab(item, path); tab != nil {
			data["adminTab"] = tab
		}
		var buf strings.Builder
		if err := set.ExecuteTemplate(&buf, "index.html", data); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	const (
		title  = `<h1 class="article-title">Import and export</h1>`
		active = `<a class="nav-link active" aria-current="page" href="/admin/config/export/csv">CSV export</a>`
	)
	out := render("/admin/config/export/csv")
	for _, want := range []string{title, active, `<a class="nav-link" href="/admin/config/import/csv">CSV import <span class="admin-tab-count">2</span></a>`,
		`<span class="admin-crumbs-current">Import and export</span>`,
		`<a href="/admin/config/import/csv" class="admin-nav-item is-active" aria-current="page" data-search-label="Import and export">`,
		`<a href="/admin/config/import/csv" class="admin-nav-tab" hidden data-search-label="CSV import" data-search-words="Excel, Excel">`} {
		if !strings.Contains(out, want) {
			t.Errorf("a tab's page lacks %s", want)
		}
	}
	out = render("/admin/config/export/csv/rows")
	for _, want := range []string{title, active, `<a href="/admin/config/export/csv">Import and export</a>`, `<span class="admin-crumbs-current">Export to CSV</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("a page under a tab lacks %s", want)
		}
	}
	if out = render("/admin/config/mail"); strings.Contains(out, title) || strings.Contains(out, "nav-tabs") {
		t.Error("the tabs on a page of none")
	}
}

// TestAdminShellLogo - the menu's logo is the site's own, with the site's
// icon for the collapsed menu; the engine's for a site without one (the
// kosatka theme's is the engine's too).
func TestAdminShellLogo(t *testing.T) {
	set := zzAdminShell(t)
	const engine = `<img src="/static/images/kosatka-logo.svg" alt="" width="30" height="30">`
	for _, c := range []struct {
		logo   any
		want   []string
		unwant []string
	}{
		{"/sites/default/files/site/logo/mark.png", []string{`<a href="/admin" class="admin-brand admin-brand--own">`,
			`<img src="/static/themes/fixture/favicon.ico" alt="" class="admin-brand-icon" width="30" height="30"><img src="/sites/default/files/site/logo/mark.png" alt="" class="admin-brand-logo">`, `<span>Example</span>`}, []string{engine}},
		{"/static/images/kosatka-logo.svg", []string{`<a href="/admin" class="admin-brand">`, engine}, []string{"admin-brand-logo", "admin-brand-icon"}},
		{"", []string{engine}, []string{"admin-brand-logo"}},
		{nil, []string{engine}, []string{"admin-brand-logo"}},
	} {
		data := map[string]any{"isAdmin": true, "siteName": "Example", "pendingPeopleCount": 0, "pageSEO": map[string]any{"Title": "x"}}
		if c.logo != nil {
			data["siteLogoURI"] = c.logo
		}
		var buf strings.Builder
		if err := set.ExecuteTemplate(&buf, "index.html", data); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range c.want {
			if !strings.Contains(out, want) {
				t.Errorf("logo %v: the menu lacks %s", c.logo, want)
			}
		}
		for _, unwant := range c.unwant {
			if strings.Contains(out, unwant) {
				t.Errorf("logo %v: the menu has %s", c.logo, unwant)
			}
		}
	}
}
