package transfer

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Menu - a menu (entity.MenuDef). Links - its links, each with those below
// it.
type Menu struct {
	Name        string     `yaml:"name"`
	Label       string     `yaml:"label"`
	Description string     `yaml:"description,omitempty"`
	InSitemap   bool       `yaml:"in_sitemap,omitempty"`
	Links       []MenuLink `yaml:"links,omitempty"`
}

// MenuLink - a menu's link (entity.MenuLinkDef) to one of: URL - an
// address, Content - a content item by its address, Term, View - a View's
// page by its display's name; none - a heading.
type MenuLink struct {
	Title   string     `yaml:"title"`
	URL     string     `yaml:"url,omitempty"`
	Content string     `yaml:"content,omitempty"`
	Term    *TermRef   `yaml:"term,flow,omitempty"`
	View    string     `yaml:"view,omitempty"`
	Enabled bool       `yaml:"enabled,omitempty"`
	Weight  int        `yaml:"weight,omitempty"`
	Links   []MenuLink `yaml:"links,omitempty"`

	// key - the link's name among the entries: its menu and the titles on
	// the way to it (File.nameThings); parent - the key of the link it is
	// below ("" - at the top).
	key, parent string
	// record - the link read from a site; lost - what it leads to is gone.
	record entity.MenuLinkDef
	lost   bool
}

// target - where the link leads, to compare.
func (l *MenuLink) target() string {
	switch {
	case l.lost:
		return "lost"
	case l.Content != "":
		return "content " + l.Content
	case l.Term != nil:
		return "term " + l.Term.name()
	case l.View != "":
		return "view " + l.View
	}
	return "url " + l.URL
}

// allLinks - the menu's links, every one after the one it is below.
func (m *Menu) allLinks() []*MenuLink { return flatLinks(m.Links) }

func flatLinks(links []MenuLink) []*MenuLink {
	var out []*MenuLink
	for i := range links {
		out = append(out, &links[i])
		out = append(out, flatLinks(links[i].Links)...)
	}
	return out
}

// linkKey - the name of a link titled title below the one named parent, or
// at the top of the menu.
func linkKey(menu, parent, title string) string {
	title = strings.TrimSpace(title)
	if parent == "" {
		return menu + ": " + title
	}
	return parent + " / " + title
}

// freeKey - key, or key with a number when it is taken.
func freeKey(key string, taken func(string) bool) string {
	free := key
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s (%d)", key, n)
	}
	return free
}

// nameLinks gives the menu's links their keys.
func (m *Menu) nameLinks() {
	used := map[string]bool{}
	var name func(links []MenuLink, parent string)
	name = func(links []MenuLink, parent string) {
		for i := range links {
			l := &links[i]
			l.parent = parent
			l.key = freeKey(linkKey(m.Name, parent, l.Title), func(k string) bool { return used[k] })
			used[l.key] = true
			name(l.Links, l.key)
		}
	}
	name(m.Links, "")
}

// renaming notes in names the keys the menu's links have before change by
// those they have after it.
func (m *Menu) renaming(names map[string]string, change func()) {
	links := m.allLinks()
	before := make([]string, len(links))
	for i, l := range links {
		before[i] = l.key
	}
	change()
	for i, l := range links {
		names[before[i]] = l.key
	}
}

// alignLinks gives the links of the file's menu the keys of the same links
// of the site's: a link keeps its place or its target, whichever stays -
// under the same parent one leading there, else titled so; else one titled
// so leading there anywhere in the menu.
func alignLinks(here, file *Menu) {
	taken := map[*MenuLink]bool{}
	used := map[string]bool{}
	there := here.allLinks()
	for _, l := range there {
		used[l.key] = true
	}
	var align func(links []MenuLink, parent string, matched bool)
	align = func(links []MenuLink, parent string, matched bool) {
		found := make([]bool, len(links))
		for _, same := range []func(a, b *MenuLink) bool{
			func(a, b *MenuLink) bool { return a.parent == parent && a.target() == b.target() && a.Title == b.Title },
			func(a, b *MenuLink) bool { return a.parent == parent && a.target() == b.target() },
			func(a, b *MenuLink) bool { return a.parent == parent && a.Title == b.Title },
			func(a, b *MenuLink) bool { return a.target() == b.target() && a.Title == b.Title },
		} {
			for i := range links {
				l := &links[i]
				if found[i] {
					continue
				}
				for _, h := range there {
					// Below a new link there is none of the site's yet.
					if taken[h] || !same(h, l) || (h.parent == parent && !matched) {
						continue
					}
					l.key, found[i], taken[h] = h.key, true, true
					break
				}
			}
		}
		for i := range links {
			l := &links[i]
			l.parent = parent
			if !found[i] {
				l.key = freeKey(linkKey(here.Name, parent, l.Title), func(k string) bool { return used[k] })
				used[l.key] = true
			}
			align(l.Links, l.key, found[i])
		}
	}
	align(file.Links, "", true)
}

// readMenus reads the menus and their links.
func (s *Site) readMenus(ctx context.Context, h *snapshot) error {
	menus, err := s.menus.Menus(ctx)
	if err != nil {
		return err
	}
	for _, d := range menus {
		links, err := s.menus.MenuLinksByMenuID(ctx, d.ID)
		if err != nil {
			return err
		}
		var ids []int
		below := map[int]entity.MenuLinkDefs{}
		for _, l := range links {
			if l.LinkType == entity.MenuLinkNode {
				ids = append(ids, l.LinkNodeIDValue())
			}
			parent := 0
			if l.ParentID != nil {
				parent = *l.ParentID
			}
			below[parent] = append(below[parent], l)
		}
		addresses, err := s.contentAddresses(ctx, ids)
		if err != nil {
			return err
		}
		m := Menu{Name: d.MachineName, Label: d.Label, Description: d.Description, InSitemap: d.InSitemap}
		m.Links = h.menuLinks(below, 0, addresses)
		m.nameLinks()
		for _, l := range m.allLinks() {
			h.links[l.key] = l.record
			if l.lost {
				h.leaveOut(SectionMenus, l.key, i18n.N("the link and those below it: what it leads to has no address or is deleted"))
			}
		}
		h.menus[d.MachineName] = d
		h.file.Menus = append(h.file.Menus, m)
	}
	slices.SortFunc(h.file.Menus, func(a, b Menu) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// menuLinks - the links below the one with the ID parent (0 - the top ones),
// with those below them; addresses - the content's by ID.
func (h *snapshot) menuLinks(below map[int]entity.MenuLinkDefs, parent int, addresses map[int]string) []MenuLink {
	var out []MenuLink
	for _, d := range below[parent] {
		l := MenuLink{Title: d.Title, Enabled: d.Enabled, Weight: d.Weight, record: d}
		switch d.LinkType {
		case entity.MenuLinkNode:
			l.Content = addresses[d.LinkNodeIDValue()]
			l.lost = l.Content == ""
		case entity.MenuLinkTerm:
			ref, ok := h.termRefs[d.LinkTermIDValue()]
			if ok {
				l.Term = &ref
			}
			l.lost = !ok
		case entity.MenuLinkView:
			name, ok := nameByID(h.displays, d.LinkViewIDValue(), func(x entity.ViewDisplayDef) int { return x.ID })
			l.View, l.lost = name, !ok
		default:
			l.URL = d.LinkURL
		}
		l.Links = h.menuLinks(below, d.ID, addresses)
		out = append(out, l)
	}
	return out
}

// withoutLost - the links a file has: none of those whose target is gone.
func withoutLost(links []MenuLink) []MenuLink {
	var out []MenuLink
	for _, l := range links {
		if !l.lost {
			l.Links = withoutLost(l.Links)
			out = append(out, l)
		}
	}
	return out
}

// dropLostLinks takes the links whose target is gone out of the file, with
// the breadcrumb rules that lead to them.
func (f *File) dropLostLinks() {
	names := map[string]string{}
	for i := range f.Menus {
		m := &f.Menus[i]
		m.Links = withoutLost(m.Links)
		m.renaming(names, m.nameLinks)
	}
	f.Breadcrumbs = slices.DeleteFunc(f.Breadcrumbs, func(r BreadcrumbRule) bool {
		_, ok := names[r.Link]
		if !ok {
			f.LeftOut = append(f.LeftOut, LeftOut{Section: SectionBreadcrumbs, Name: r.key, Setting: i18n.N("the rule: its menu link isn't in the file")})
		}
		return !ok
	})
	for i := range f.Breadcrumbs {
		f.Breadcrumbs[i].Link = names[f.Breadcrumbs[i].Link]
	}
}

// contentAddresses - the addresses of the content items with ids.
func (s *Site) contentAddresses(ctx context.Context, ids []int) (map[int]string, error) {
	nodes, err := s.nodes.ByIDs(entity.WithAllNodeTypes(ctx), ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int]string, len(nodes))
	for id, n := range nodes {
		out[id] = n.Slug
	}
	return out, nil
}

// contentAt - the content item at address; its ID is 0 when there is none.
func (s *Site) contentAt(ctx context.Context, address string) (entity.Node, error) {
	n, err := s.nodes.BySlug(entity.WithAllNodeTypes(ctx), address)
	if entity.IsNotFound(err) {
		return entity.Node{}, nil
	}
	if err != nil {
		return entity.Node{}, err
	}
	return *n, nil
}

func (c *comparison) checkMenu(p *Messages, v *Menu, isNew bool) {
	if isNew && !machineName.MatchString(v.Name) {
		p.add(errMachineName)
	}
}

func (c *comparison) checkMenuLink(ctx context.Context, p *Messages, menu string, v *MenuLink) error {
	if !c.brought(KindMenu, menu) {
		p.add(i18n.Errorf("its menu can't be applied"))
	}
	if v.parent != "" && !c.brought(KindMenuLink, v.parent) {
		p.add(i18n.Errorf("the link it is below can't be applied"))
	}
	targets := 0
	for _, set := range []bool{v.URL != "", v.Content != "", v.Term != nil, v.View != ""} {
		if set {
			targets++
		}
	}
	if targets > 1 {
		p.add(i18n.Errorf("it leads to more than one of url, content, term and view"))
	}
	if v.Content != "" {
		n, err := c.site.contentAt(ctx, v.Content)
		if err != nil {
			return err
		}
		if n.ID == 0 {
			p.add(i18n.Errorf("no content at the address \"@path\": bring it first", "@path", v.Content))
		}
	}
	if v.Term != nil {
		c.checkTermRef(p, *v.Term)
	}
	if v.View != "" {
		c.checkDisplay(p, v.View, entity.ViewDisplayTypePage)
	}
	return nil
}

// checkTermRef - the term is there, or the file brings it.
func (c *comparison) checkTermRef(p *Messages, r TermRef) {
	if !c.available(KindTerm, r.name()) {
		p.add(noTerm(r))
	}
}

func (w *writer) saveMenu(ctx context.Context, e entry) error {
	v := e.value.(*Menu)
	d, ok := w.here.menus[v.Name]
	d.MachineName, d.Label, d.Description, d.InSitemap = v.Name, v.Label, v.Description, v.InSitemap
	if ok {
		_, err := w.site.menus.UpdateMenu(ctx, d)
		return err
	}
	created, err := w.site.menus.CreateMenu(ctx, d)
	if err == nil {
		w.here.menus[v.Name] = *created
	}
	return err
}

// saveMenuLink saves a link; the one it is below is there by then.
func (w *writer) saveMenuLink(ctx context.Context, e entry) error {
	v := e.value.(*MenuLink)
	d, ok := w.here.links[v.key]
	d.MenuID, d.Title, d.Enabled, d.Weight = w.here.menus[e.owner].ID, v.Title, v.Enabled, v.Weight
	d.ParentID = nil
	if v.parent != "" {
		id := w.here.links[v.parent].ID
		d.ParentID = &id
	}
	d.LinkType, d.LinkURL, d.LinkNodeID, d.LinkTermID, d.LinkViewID = entity.MenuLinkURL, v.URL, nil, nil, nil
	switch {
	case v.Content != "":
		n, err := w.site.contentAt(ctx, v.Content)
		if err != nil {
			return err
		}
		d.LinkType, d.LinkNodeID = entity.MenuLinkNode, &n.ID
	case v.Term != nil:
		id := w.here.terms[v.Term.name()].ID
		d.LinkType, d.LinkTermID = entity.MenuLinkTerm, &id
	case v.View != "":
		id := w.here.displays[v.View].ID
		d.LinkType, d.LinkViewID = entity.MenuLinkView, &id
	}
	if ok {
		_, err := w.site.menus.UpdateMenuLink(ctx, d)
		return err
	}
	created, err := w.site.menus.CreateMenuLink(ctx, d)
	if err == nil {
		w.here.links[v.key] = *created
	}
	return err
}
