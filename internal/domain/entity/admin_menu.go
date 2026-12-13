package entity

import (
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// AdminMenuSection - a section of the admin toolbar: a link (Path set, no
// Items) or a dropdown of Items. Icon - its icon's name (admin_nav_icon,
// admin/icons.html): the menu shows it by the label, and alone when
// collapsed. Keywords - as AdminMenuItem's, for a section that is a link.
type AdminMenuSection struct {
	Label    string
	Path     string
	Icon     string
	Keywords string
	// Exact - the section is current on its Path only, not the pages
	// under it (the Overview, /admin).
	Exact bool
	Items []AdminMenuItem
	// CreateContent - the section ends with the "Create content" submenu
	// (the user's creatable types).
	CreateContent bool
}

// AdminMenuItem - a link in a section. Group starts a titled group within
// the dropdown; Module/Feature hide the item while that module or feature
// is off; Permission - needed besides access to the admin. Count - the
// number shown by it (what waits there, e.g. new reports): set for each
// page from its counter (service.RegisterAdminMenuCount), 0 - none;
// CountLabel - what the number counts where the Overview lists it ("" -
// the item's Label). Keywords - what else finds the page in the admin's
// search (admin/header.html, admin.js) besides its label: what's on it,
// other names for it - comma-separated, an i18n.N source (translated, the
// translation may name more; the English words find it too).
//
// TabsFrom - a core's item of tabs: the modules' items whose addresses are
// under these are its Tabs, in the modules' order, not items of the menu.
// It leads to the first of them (Path); with none it isn't shown. The
// pages of the tabs have its label as their title and the tabs under it
// (admin/layout.html).
type AdminMenuItem struct {
	Label      string
	Path       string
	Group      string
	Module     string
	Feature    string
	Permission string
	Count      int
	CountLabel string
	Keywords   string
	TabsFrom   []string
	Tabs       []AdminMenuItem
}

// AdminMenuWithTabs - item of tabs (TabsFrom) with these ones, leading to
// the first; false - there are none, and so no item.
func AdminMenuWithTabs(item AdminMenuItem, tabs []AdminMenuItem) (AdminMenuItem, bool) {
	if len(tabs) == 0 {
		return item, false
	}
	item.Path, item.Tabs = tabs[0].Path, tabs
	return item, true
}

// AdminMenuTab - the tab of item path belongs to (as AdminMenuCurrent's
// item); nil - none.
func AdminMenuTab(item AdminMenuItem, path string) *AdminMenuItem {
	var tab *AdminMenuItem
	for i, t := range item.Tabs {
		if pathUnder(path, t.Path) && (tab == nil || len(t.Path) > len(tab.Path)) {
			tab = &item.Tabs[i]
		}
	}
	return tab
}

// Admin menu groups (AdminMenuItem.Group) of the Configuration section;
// AdminGroupModules - the modules' settings pages, AdminGroupTexts - the
// texts' and files', AdminGroupSite - the site's own (a module's page may
// join them too).
var (
	AdminGroupSite     = i18n.N("Site")
	AdminGroupTexts    = i18n.N("Texts and files")
	adminGroupSearch   = i18n.N("Search and SEO")
	AdminGroupModules  = i18n.N("Modules")
	adminGroupSecurity = i18n.N("Security")
)

// Admin menu sections a module's page joins (ModuleMenuItem.Section):
// their labels.
var (
	AdminSectionContent       = i18n.N("Content")
	AdminSectionStructure     = i18n.N("Structure")
	AdminSectionConfiguration = i18n.N("Configuration")
	AdminSectionReports       = i18n.N("Reports")
)

// AdminMenu - the admin toolbar, in order: the core's sections with the
// registered modules' pages added to theirs (each item tagged with its
// module): a tab of the core's item that gathers such pages (TabsFrom),
// else after the last item of the item's group, else at the end. Labels
// are i18n.N sources, translated when rendered.
func AdminMenu() []AdminMenuSection {
	out := make([]AdminMenuSection, len(adminMenu))
	for i, sec := range adminMenu {
		sec.Items = slices.Clone(sec.Items)
		out[i] = sec
	}
	for _, m := range Modules {
		for _, it := range m.AdminMenu {
			item := it.Item
			item.Module = m.Name
			addModuleItem(out, it.Section, item)
		}
	}
	for i := range out {
		items := out[i].Items[:0]
		for _, it := range out[i].Items {
			if len(it.TabsFrom) > 0 {
				var ok bool
				if it, ok = AdminMenuWithTabs(it, it.Tabs); !ok {
					continue
				}
			}
			items = append(items, it)
		}
		out[i].Items = items
	}
	return out
}

// addModuleItem adds a module's item to the menu: to the tabs of the item
// that gathers such pages, else to section.
func addModuleItem(menu []AdminMenuSection, section string, item AdminMenuItem) {
	for i := range menu {
		for j := range menu[i].Items {
			to := &menu[i].Items[j]
			if slices.ContainsFunc(to.TabsFrom, func(p string) bool { return pathUnder(item.Path, p) }) {
				to.Tabs = append(to.Tabs, item)
				return
			}
		}
	}
	for i := range menu {
		if menu[i].Label == section {
			menu[i].Items = insertInGroup(menu[i].Items, item)
		}
	}
}

// insertInGroup - items with item after the last one of its group (a
// group's items stay together under its title), else at the end.
func insertInGroup(items []AdminMenuItem, item AdminMenuItem) []AdminMenuItem {
	at := len(items)
	if item.Group != "" {
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Group == item.Group {
				at = i + 1
				break
			}
		}
	}
	return slices.Insert(items, at, item)
}

// adminMenu - the core's admin toolbar.
var adminMenu = []AdminMenuSection{
	{Label: i18n.N("Overview"), Path: "/admin", Icon: "overview", Exact: true, Keywords: i18n.N("dashboard, home, summary, needs attention")},
	{Label: AdminSectionContent, Icon: "content", CreateContent: true, Items: []AdminMenuItem{
		{Label: i18n.N("Content"), Path: "/admin/content", Keywords: i18n.N("articles, pages, posts, publish, unpublish, edit, delete")},
		{Label: i18n.N("Changes"), Path: "/admin/content/changes", Permission: "view content revisions", Keywords: i18n.N("revisions, history, versions, recent changes, who changed")},
		{Label: i18n.N("Pending moderation"), Path: "/admin/moderation", Keywords: i18n.N("moderation, approve, review, queue, unpublished")},
		{Label: i18n.N("Comments"), Path: "/admin/content/comment", Keywords: i18n.N("replies, approve, spam")},
		{Label: i18n.N("Media library"), Path: "/admin/content/media", Permission: "administer content", Keywords: i18n.N("images, pictures, photos, files, uploads, media")},
		{Label: i18n.N("Users' files"), Path: "/admin/content/files", Permission: "administer user files", Keywords: i18n.N("uploads, documents, attachments")},
		{Label: i18n.N("Trash"), Path: "/admin/content/trash", Permission: "administer content", Keywords: i18n.N("deleted, restore, recycle bin")},
	}},
	{Label: AdminSectionStructure, Icon: "structure", Items: []AdminMenuItem{
		{Label: i18n.N("Content types"), Path: "/admin/config/content-types", Keywords: i18n.N("fields, form, display, detail page, types")},
		{Label: i18n.N("Field sets"), Path: "/admin/config/field-sets", Keywords: i18n.N("field groups, shared fields")},
		{Label: i18n.N("Taxonomy"), Path: "/admin/config/taxonomy", Keywords: i18n.N("vocabularies, terms, tags, categories")},
		{Label: i18n.N("Views (lists)"), Path: "/admin/config/views", Keywords: i18n.N("lists, listings, queries, filters, sorting, pages, blocks")},
		{Label: i18n.N("Menus"), Path: "/admin/config/menus", Keywords: i18n.N("navigation, links, main menu, footer")},
		{Label: i18n.N("Blocks"), Path: "/admin/config/blocks", Keywords: i18n.N("regions, sidebar, widgets, layout")},
		{Label: i18n.N("Breadcrumbs"), Path: "/admin/config/breadcrumbs", Keywords: i18n.N("navigation trail, path")},
	}},
	{Label: i18n.N("Appearance"), Path: "/admin/config/appearance", Icon: "appearance", Keywords: i18n.N("themes, design, colours, colors, styles, templates, themes catalog")},
	{Label: i18n.N("Modules"), Path: "/admin/config/modules", Icon: "modules", Keywords: i18n.N("extensions, plugins, features, enable, disable, install, uninstall, versions, updates")},
	{Label: AdminSectionConfiguration, Icon: "configuration", Items: []AdminMenuItem{
		{Label: i18n.N("Site information"), Path: "/admin/config/system/site-information", Group: AdminGroupSite, Keywords: i18n.N("site name, slogan, site address, URL, e-mail, language, time zone, front page, 404 page, 403 page, logo, icon, favicon, organization")},
		{Label: i18n.N("Date formats"), Path: "/admin/config/date-formats", Group: AdminGroupSite, Keywords: i18n.N("dates, time, format")},
		{Label: i18n.N("Interface translations"), Path: "/admin/config/translations", Group: AdminGroupSite, Keywords: i18n.N("languages, translation, localization, strings, language packs")},
		{Label: i18n.N("Settings transfer"), Path: "/admin/config/settings-transfer", Group: AdminGroupSite, Permission: "full_access", Keywords: i18n.N("export, import, copy settings, another site, configuration file, backup")},
		// The pages of the modules' imports and exports (modulekit/importkit:
		// PagesPath, ExportsPath).
		{Label: i18n.N("Import and export"), Group: AdminGroupSite, TabsFrom: []string{"/admin/config/import", "/admin/config/export"}, Keywords: i18n.N("bring content, download content, migrate, table, another CMS")},
		{Label: i18n.N("Maintenance mode"), Path: "/admin/config/maintenance", Group: AdminGroupSite, Keywords: i18n.N("offline, closed, downtime")},
		{Label: i18n.N("Performance"), Path: "/admin/config/performance", Group: AdminGroupSite, Keywords: i18n.N("cache, clear cache, speed, thumbnails")},
		{Label: i18n.N("Statistics"), Path: "/admin/config/statistics", Group: AdminGroupSite, Keywords: i18n.N("views, view counts, counters")},
		{Label: i18n.N("Mail"), Path: "/admin/config/mail", Group: AdminGroupSite, Permission: "full_access", Keywords: i18n.N("e-mail, email, SMTP, sender, test email, mail log, email templates")},
		{Label: i18n.N("Text formats"), Path: "/admin/config/text-formats", Group: AdminGroupTexts, Keywords: i18n.N("HTML, editor, allowed tags, filters")},
		{Label: i18n.N("File upload policy"), Path: "/admin/config/upload-settings", Group: AdminGroupTexts, Keywords: i18n.N("uploads, file size, image size, extensions, formats, limits")},
		{Label: i18n.N("Image styles"), Path: "/admin/config/image-styles", Group: AdminGroupTexts, Keywords: i18n.N("thumbnails, resize, crop, image sizes")},
		{Label: i18n.N("Search"), Path: "/admin/config/search", Group: adminGroupSearch, Keywords: i18n.N("site search, live search, results")},
		{Label: "SEO", Path: "/admin/config/seo", Group: adminGroupSearch, Keywords: i18n.N("meta tags, title, description, og:image, Open Graph, schema.org, structured data")},
		{Label: i18n.N("URL aliases"), Path: "/admin/config/url-aliases", Group: adminGroupSearch, Keywords: i18n.N("paths, addresses, URLs, slugs")},
		{Label: i18n.N("Redirects"), Path: "/admin/config/redirects", Group: adminGroupSearch, Keywords: i18n.N("301, old addresses, moved pages")},
		{Label: i18n.N("Counters and codes"), Path: "/admin/config/integrations", Group: adminGroupSearch, Keywords: i18n.N("analytics, Yandex.Metrica, Google Analytics, site verification, custom code, cookie banner, consent")},
		{Label: i18n.N("Comments"), Path: "/admin/config/comments", Group: adminGroupSecurity, Permission: "administer comments", Keywords: i18n.N("comment settings, spam, bots, stop words, approval")},
		{Label: i18n.N("Access blocking"), Path: "/admin/config/robots", Group: adminGroupSecurity, Keywords: i18n.N("bots, crawlers, robots.txt, IP, block, ban, User-Agent")},
		{Label: i18n.N("Spam protection (reCAPTCHA)"), Path: "/admin/config/captcha", Group: adminGroupSecurity, Permission: "full_access", Keywords: i18n.N("captcha, recaptcha, Google, spam, bots")},
	}},
	{Label: i18n.N("Users"), Icon: "users", Items: []AdminMenuItem{
		{Label: i18n.N("User list"), Path: "/admin/users", Permission: "administer users", Keywords: i18n.N("users, accounts, people, members, block, registrations")},
		{Label: i18n.N("Roles"), Path: "/admin/users/roles", Permission: "administer permissions", Keywords: i18n.N("administrator, editor, groups")},
		{Label: i18n.N("Permissions"), Path: "/admin/users/permissions", Permission: "administer permissions", Keywords: i18n.N("access, rights, roles")},
		{Label: i18n.N("User fields"), Path: "/admin/users/fields", Permission: "administer users", Keywords: i18n.N("profile fields, profile")},
		{Label: i18n.N("Account settings"), Path: "/admin/config/account", Permission: "administer users", Keywords: i18n.N("registration, sign up, profiles, avatar, two-factor, 2FA, delete account")},
		{Label: i18n.N("Social login"), Path: "/admin/config/oauth", Permission: "full_access", Keywords: i18n.N("OAuth, Google, VK, Yandex, sign in with")},
	}},
	{Label: AdminSectionReports, Icon: "reports", Items: []AdminMenuItem{
		{Label: i18n.N("Status report"), Path: "/admin/reports/status", Keywords: i18n.N("status, health, version, database, migrations, updates, checks")},
		{Label: i18n.N("Popular content"), Path: "/admin/reports/popular", Keywords: i18n.N("most viewed, views, top")},
	}},
}

// AdminMenuCurrent - the section and item of menu path belongs to: the
// item whose Path, or a tab's, is path or a prefix of it at a "/" (the
// longest such); a section that is a link counts as its own item. False -
// none.
func AdminMenuCurrent(menu []AdminMenuSection, path string) (AdminMenuSection, AdminMenuItem, bool) {
	var section AdminMenuSection
	var item AdminMenuItem
	longest := 0
	closer := func(p string) bool {
		if len(p) <= longest || !pathUnder(path, p) {
			return false
		}
		longest = len(p)
		return true
	}
	for _, s := range menu {
		if s.Path != "" && (!s.Exact || path == s.Path) && closer(s.Path) {
			section, item = s, AdminMenuItem{Label: s.Label, Path: s.Path}
		}
		for _, it := range s.Items {
			found := closer(it.Path)
			for _, tab := range it.Tabs {
				found = closer(tab.Path) || found
			}
			if found {
				section, item = s, it
			}
		}
	}
	return section, item, longest > 0
}

// pathUnder - path is p or is under it.
func pathUnder(path, p string) bool {
	return p != "" && (path == p || strings.HasPrefix(path, strings.TrimSuffix(p, "/")+"/"))
}
