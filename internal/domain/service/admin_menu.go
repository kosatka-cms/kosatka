package service

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// adminMenuCount - an admin menu item's counter and what it counts.
type adminMenuCount struct {
	count func(ctx context.Context) (int, error)
	label string
}

// adminMenuCounts - the counters of admin menu items, by the item's path
// (RegisterAdminMenuCount).
var (
	adminMenuCountsMu sync.RWMutex
	adminMenuCounts   = map[string]adminMenuCount{}
)

// RegisterAdminMenuCount sets the counter of the admin menu item at path:
// the number shown by it (what waits there - new reports, say), counted
// for each admin page while the item is shown; label (i18n.N, optional) -
// what it counts, where the Overview lists it ("" - the item's label).
func RegisterAdminMenuCount(path string, count func(ctx context.Context) (int, error), label ...string) {
	adminMenuCountsMu.Lock()
	defer adminMenuCountsMu.Unlock()
	c := adminMenuCount{count: count}
	if len(label) > 0 {
		c.label = label[0]
	}
	adminMenuCounts[path] = c
}

// CountAdminMenu fills the Count of menu's items that have a counter; one
// that can't count shows none (logged). An item of tabs shows the sum of
// theirs.
func CountAdminMenu(ctx context.Context, menu []entity.AdminMenuSection, logger *slog.Logger) {
	adminMenuCountsMu.RLock()
	defer adminMenuCountsMu.RUnlock()
	count := func(item *entity.AdminMenuItem) {
		c, ok := adminMenuCounts[item.Path]
		if !ok {
			return
		}
		n, err := c.count(ctx)
		if err != nil {
			LogFallback(logger, err, "counting an admin menu item (none shown)", "path", item.Path)
			return
		}
		item.Count, item.CountLabel = n, c.label
	}
	for i := range menu {
		for j := range menu[i].Items {
			item := &menu[i].Items[j]
			if len(item.Tabs) == 0 {
				count(item)
				continue
			}
			for k := range item.Tabs {
				count(&item.Tabs[k])
				item.Count += item.Tabs[k].Count
			}
		}
	}
}

// VisibleAdminMenu - the admin toolbar for one user (entity.AdminMenu):
// items and tabs of disabled modules and features and those whose
// permission the user lacks (has) are dropped, and so are items of tabs
// and dropdown sections left empty.
func VisibleAdminMenu(has func(permission string) bool) []entity.AdminMenuSection {
	hidden := func(item entity.AdminMenuItem) bool {
		return (item.Module != "" && !ModuleEnabled(item.Module)) ||
			(item.Feature != "" && !FeatureEnabled(item.Feature)) ||
			(item.Permission != "" && (has == nil || !has(item.Permission)))
	}
	menu := entity.AdminMenu()
	out := make([]entity.AdminMenuSection, 0, len(menu))
	for _, section := range menu {
		if section.Path != "" {
			out = append(out, section)
			continue
		}
		items := make([]entity.AdminMenuItem, 0, len(section.Items))
		for _, item := range section.Items {
			if hidden(item) {
				continue
			}
			if len(item.Tabs) > 0 {
				var ok bool
				if item, ok = entity.AdminMenuWithTabs(item, slices.DeleteFunc(item.Tabs, hidden)); !ok {
					continue
				}
			}
			items = append(items, item)
		}
		if len(items) == 0 {
			continue
		}
		section.Items = items
		out = append(out, section)
	}
	return out
}
