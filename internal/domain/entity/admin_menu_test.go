package entity

import "testing"

// TestInsertInGroup - a module's item goes after the last item of its
// group, one without a group (or of a group not there) at the end.
func TestInsertInGroup(t *testing.T) {
	items := []AdminMenuItem{{Label: "a", Group: "site"}, {Label: "b", Group: "texts"}, {Label: "c", Group: "texts"}, {Label: "d", Group: "modules"}}
	labels := func(items []AdminMenuItem) string {
		s := ""
		for _, it := range items {
			s += it.Label
		}
		return s
	}
	if got := labels(insertInGroup(append([]AdminMenuItem(nil), items...), AdminMenuItem{Label: "x", Group: "texts"})); got != "abcxd" {
		t.Errorf("in its group: %s", got)
	}
	if got := labels(insertInGroup(append([]AdminMenuItem(nil), items...), AdminMenuItem{Label: "x"})); got != "abcdx" {
		t.Errorf("no group: %s", got)
	}
	if got := labels(insertInGroup(append([]AdminMenuItem(nil), items...), AdminMenuItem{Label: "x", Group: "other"})); got != "abcdx" {
		t.Errorf("a group not there: %s", got)
	}
}

// TestAdminMenuTabs - the modules' pages under an item's TabsFrom are its
// tabs, in the modules' order and whatever section they name; the item
// leads to the first and is there only with them.
func TestAdminMenuTabs(t *testing.T) {
	tabbed := func() (item AdminMenuItem, others []string) {
		for _, sec := range AdminMenu() {
			for _, it := range sec.Items {
				if len(it.TabsFrom) > 0 {
					item = it
				} else if it.Module != "" {
					others = append(others, sec.Label+"/"+it.Label)
				}
			}
		}
		return item, others
	}
	withModules(t)
	if item, _ := tabbed(); item.Label != "" {
		t.Errorf("an item of tabs without tabs: %+v", item)
	}
	withModules(t,
		Module{Name: "shop", AdminMenu: []ModuleMenuItem{
			{Section: AdminSectionConfiguration, Item: AdminMenuItem{Label: "Shop", Path: "/admin/config/shop", Group: AdminGroupModules}},
			{Section: AdminSectionConfiguration, Item: AdminMenuItem{Label: "Shop export", Path: "/admin/config/export/shop", Group: AdminGroupModules}},
		}},
		Module{Name: "old", AdminMenu: []ModuleMenuItem{{Section: AdminSectionContent, Item: AdminMenuItem{Label: "Old site", Path: "/admin/config/import/old"}}}},
	)
	for range 2 { // the core's menu stays as it is
		item, others := tabbed()
		if item.Path != "/admin/config/export/shop" || len(item.Tabs) != 2 || item.Tabs[0].Module != "shop" || item.Tabs[1].Label != "Old site" || item.Tabs[1].Module != "old" {
			t.Errorf("tabs: %+v", item)
		}
		if len(others) != 1 || others[0] != "Configuration/Shop" {
			t.Errorf("items of the menu: %v", others)
		}
	}
	section, item, ok := AdminMenuCurrent(AdminMenu(), "/admin/config/import/old/rows")
	if !ok || section.Label != AdminSectionConfiguration || len(item.Tabs) != 2 {
		t.Fatalf("the item of a tab's page: %v %+v", ok, item)
	}
	if tab := AdminMenuTab(item, "/admin/config/import/old/rows"); tab == nil || tab.Label != "Old site" {
		t.Errorf("the tab: %+v", tab)
	}
	if tab := AdminMenuTab(item, "/admin/config/import/older"); tab != nil {
		t.Errorf("a tab of another page: %+v", tab)
	}
}
