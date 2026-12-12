package transfer

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"gopkg.in/yaml.v3"
)

// Kind - what a setting is of: a section's things, and the things inside
// them compared on their own - a vocabulary's terms, the content types'
// fields and a type's place for them, a menu's links, a block's places.
type Kind string

// The kinds, in the order they are applied and shown.
const (
	KindDateFormat   Kind = "date format"
	KindImageStyle   Kind = "image style"
	KindTextFormat   Kind = "text format"
	KindRole         Kind = "role"
	KindProfileField Kind = "profile field"
	KindVocabulary   Kind = "vocabulary"
	KindTerm         Kind = "term"
	KindContentType  Kind = "content type"
	KindField        Kind = "field"
	KindTypeField    Kind = "type's field"
	KindView         Kind = "view"
	KindDisplay      Kind = "view display"
	KindMenu         Kind = "menu"
	KindMenuLink     Kind = "menu link"
	KindBlock        Kind = "block"
	KindPlacement    Kind = "block placement"
	KindFrontPage    Kind = "front page"
	KindSEOTemplate  Kind = "SEO template"
	KindSEORule      Kind = "SEO rule"
	KindBreadcrumb   Kind = "breadcrumb rule"
	KindSearchType   Kind = "searched type"
	KindSearch       Kind = "search"
)

// kindLabels - the kinds as interface strings.
var kindLabels = []string{
	i18n.N("date format"), i18n.N("image style"), i18n.N("text format"), i18n.N("role"), i18n.N("profile field"),
	i18n.N("vocabulary"), i18n.N("term"), i18n.N("content type"), i18n.N("field"), i18n.N("type's field"),
	i18n.N("view"), i18n.N("view display"), i18n.N("menu"), i18n.N("menu link"), i18n.N("block"), i18n.N("block placement"),
	i18n.N("front page"), i18n.N("SEO template"), i18n.N("SEO rule"), i18n.N("breadcrumb rule"), i18n.N("searched type"), i18n.N("search"),
}

// label - the kind in a message (Messages).
func (k Kind) label() error { return &i18n.Error{Source: string(k)} }

// Label - the kind in the request's language.
func (k Kind) Label(ctx context.Context) string { return i18n.T(ctx, string(k)) }

// section - the file's section the kind belongs to.
func (k Kind) section() string {
	switch k {
	case KindDateFormat:
		return SectionDateFormats
	case KindImageStyle:
		return SectionImageStyles
	case KindTextFormat:
		return SectionTextFormats
	case KindRole:
		return SectionRoles
	case KindProfileField:
		return SectionProfileFields
	case KindVocabulary, KindTerm:
		return SectionVocabularies
	case KindView, KindDisplay:
		return SectionViews
	case KindMenu, KindMenuLink:
		return SectionMenus
	case KindBlock, KindPlacement:
		return SectionBlocks
	case KindFrontPage:
		return SectionFrontPage
	case KindSEOTemplate, KindSEORule:
		return SectionSEO
	case KindBreadcrumb:
		return SectionBreadcrumbs
	case KindSearchType, KindSearch:
		return SectionSearch
	}
	return SectionContentTypes
}

// labelled - the kind's things have a label, and need it.
func (k Kind) labelled() bool {
	switch k {
	case KindField, KindPlacement, KindFrontPage, KindSEOTemplate, KindSEORule, KindBreadcrumb, KindSearchType, KindSearch:
		return false
	}
	return true
}

// entryKey - a thing's kind and name, unique in a file.
type entryKey struct {
	kind Kind
	name string
}

// entry - a thing of a file: its name in the comparison, its label, the
// thing itself (a pointer to one of File's types) and what it is in.
type entry struct {
	entryKey
	label string
	value any
	// owner - a term's vocabulary, a type's field's content type, a
	// display's View, a link's menu, a placement's theme.
	owner string
}

// termName, typeFieldName - the names of a vocabulary's term and a type's
// field.
func termName(vocabulary, slug string) string { return vocabulary + ": " + slug }
func typeFieldName(typ, field string) string  { return typ + "." + field }

// entries - everything the file has, flat, in the order it is applied.
func (f *File) entries() []entry {
	var out []entry
	add := func(k Kind, owner, name, label string, value any) {
		e := entry{entryKey: entryKey{kind: k, name: name}, label: label, value: value, owner: owner}
		switch {
		case name == "":
		case k == KindTerm:
			e.name = termName(owner, name)
		case k == KindTypeField:
			e.name = typeFieldName(owner, name)
		}
		out = append(out, e)
	}
	for i := range f.DateFormats {
		d := &f.DateFormats[i]
		add(KindDateFormat, "", d.Name, d.Label, d)
	}
	for i := range f.ImageStyles {
		s := &f.ImageStyles[i]
		add(KindImageStyle, "", s.Name, s.Label, s)
	}
	for i := range f.TextFormats {
		t := &f.TextFormats[i]
		add(KindTextFormat, "", t.Name, t.Label, t)
	}
	for i := range f.Roles {
		r := &f.Roles[i]
		add(KindRole, "", r.Name, r.Label, r)
	}
	for i := range f.ProfileFields {
		p := &f.ProfileFields[i]
		add(KindProfileField, "", p.Name, p.Label, p)
	}
	for i := range f.Vocabularies {
		v := &f.Vocabularies[i]
		add(KindVocabulary, "", v.Name, v.Label, v)
	}
	for i := range f.Vocabularies {
		v := &f.Vocabularies[i]
		for j := range v.Terms {
			add(KindTerm, v.Name, v.Terms[j].Slug, v.Terms[j].Name, &v.Terms[j])
		}
	}
	for i := range f.ContentTypes {
		t := &f.ContentTypes[i]
		add(KindContentType, "", t.Name, t.Label, t)
	}
	for i := range f.Fields {
		add(KindField, "", f.Fields[i].Name, "", &f.Fields[i])
	}
	for i := range f.ContentTypes {
		t := &f.ContentTypes[i]
		for j := range t.Fields {
			add(KindTypeField, t.Name, t.Fields[j].Field, t.Fields[j].Label, &t.Fields[j])
		}
	}
	for i := range f.Views {
		v := &f.Views[i]
		add(KindView, "", v.Name, v.Label, v)
	}
	for i := range f.ViewDisplays {
		v := &f.ViewDisplays[i]
		add(KindDisplay, v.View, v.Name, v.Label, v)
	}
	for i := range f.Menus {
		m := &f.Menus[i]
		add(KindMenu, "", m.Name, m.Label, m)
	}
	for i := range f.Menus {
		for _, l := range f.Menus[i].allLinks() {
			add(KindMenuLink, f.Menus[i].Name, l.key, l.Title, l)
		}
	}
	for i := range f.Blocks {
		b := &f.Blocks[i]
		add(KindBlock, "", b.Name, b.Title, b)
	}
	for i := range f.BlockPlacements {
		p := &f.BlockPlacements[i]
		add(KindPlacement, p.Theme, p.key, p.Title, p)
	}
	if f.FrontPage != nil {
		add(KindFrontPage, "", frontPageName, "", f.FrontPage)
	}
	for i := range f.SEOTemplates {
		t := &f.SEOTemplates[i]
		add(KindSEOTemplate, "", t.name(), "", t)
	}
	for i := range f.SEORules {
		r := &f.SEORules[i]
		add(KindSEORule, "", r.key, "", r)
	}
	for i := range f.Breadcrumbs {
		r := &f.Breadcrumbs[i]
		add(KindBreadcrumb, "", r.key, "", r)
	}
	for i := range f.SearchTypes {
		t := &f.SearchTypes[i]
		add(KindSearchType, "", t.ContentType, t.Label, t)
	}
	if f.Search != nil {
		add(KindSearch, "", searchName, "", f.Search)
	}
	return out
}

// frontPageName - the name of the only front page.
const frontPageName = "view"

// Difference - a setting that differs: its key ("settings.max_len"), the
// value here and in the file ("" - none).
type Difference struct {
	Key  string
	Here string
	File string
}

// differences - how the thing in the file differs from the same here, the
// things compared on their own (terms, fields) left out.
func differences(here, file any) ([]Difference, error) {
	a, err := tree(here)
	if err != nil {
		return nil, err
	}
	b, err := tree(file)
	if err != nil {
		return nil, err
	}
	return diffTrees("", a, b), nil
}

// tree - a thing of a file as its YAML keys.
func tree(v any) (map[string]any, error) {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	switch v := v.(type) {
	case *Role:
		// Each is told on its own.
		granted := map[string]any{}
		for _, p := range v.Permissions {
			granted[p] = true
		}
		out["permissions"] = granted
	case *Vocabulary:
		delete(out, "terms")
	case *ContentType:
		delete(out, "fields")
	case *View:
		// The name is the site's own.
		delete(out, "name")
		keyRows(out, v.ViewConfig)
	case *ViewDisplay:
		delete(out, "unpublished")
		keyRows(out, v.ViewConfig)
	case *Menu:
		delete(out, "links")
	case *MenuLink:
		delete(out, "links")
		if v.parent != "" {
			out["below"] = v.parent
		}
	}
	return out, nil
}

// rowList - a View's filters, sorts or fields to compare one by one: order
// - what they are by, rows - the rest of them.
type rowList struct {
	order []string
	rows  map[string]any
}

// keyRows replaces the lists of a View's rows in its tree by rowLists.
func keyRows(out map[string]any, c ViewConfig) {
	list := func(key string, n int, target func(i int) string) {
		l := rowList{rows: map[string]any{}}
		rows, _ := out[key].([]any)
		for i := range n {
			name := freeKey(target(i), func(k string) bool { _, ok := l.rows[k]; return ok })
			l.order = append(l.order, name)
			l.rows[name] = rows[i]
		}
		out[key] = l
	}
	list("filters", len(c.Filters), func(i int) string { return c.Filters[i].target() })
	list("sorts", len(c.Sorts), func(i int) string { return c.Sorts[i].target() })
	list("fields", len(c.Fields), func(i int) string { return c.Fields[i].target() })
}

// diffRows - how the rows of file differ from those here: a row one of them
// hasn't is told whole, another order of those both have once.
func diffRows(prefix string, here, file rowList) []Difference {
	var out []Difference
	common := func(l, other rowList) []any {
		var names []any
		for _, n := range l.order {
			if _, ok := other.rows[n]; ok {
				names = append(names, n)
			}
		}
		return names
	}
	for _, n := range slices.Sorted(maps.Keys(here.rows)) {
		a, _ := here.rows[n].(map[string]any)
		if b, ok := file.rows[n].(map[string]any); ok {
			out = append(out, diffTrees(prefix+n+".", a, b)...)
		} else {
			out = append(out, Difference{Key: prefix + n, Here: shown(a)})
		}
	}
	for _, n := range file.order {
		if _, ok := here.rows[n]; !ok {
			out = append(out, Difference{Key: prefix + n, File: shown(file.rows[n])})
		}
	}
	if a, b := common(here, file), common(file, here); !slices.Equal(a, b) {
		out = append(out, Difference{Key: prefix + "order", Here: shown(a), File: shown(b)})
	}
	return out
}

// diffTrees - the keys of here and file whose values differ, sorted; a
// mapping's are told one by one.
func diffTrees(prefix string, here, file map[string]any) []Difference {
	keys := make([]string, 0, len(here)+len(file))
	for k := range here {
		keys = append(keys, k)
	}
	for k := range file {
		if _, ok := here[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []Difference
	for _, k := range keys {
		a, b := here[k], file[k]
		if ar, ok := a.(rowList); ok {
			br, _ := b.(rowList)
			out = append(out, diffRows(prefix+k+".", ar, br)...)
			continue
		}
		am, aMap := a.(map[string]any)
		bm, bMap := b.(map[string]any)
		switch {
		case (aMap || a == nil) && (bMap || b == nil):
			out = append(out, diffTrees(prefix+k+".", am, bm)...)
		case !reflect.DeepEqual(a, b):
			// An absent switch is an off one.
			if _, ok := a.(bool); ok && b == nil {
				b = false
			} else if _, ok := b.(bool); ok && a == nil {
				a = false
			}
			out = append(out, Difference{Key: prefix + k, Here: shown(a), File: shown(b)})
		}
	}
	return out
}

// shownLen - the longest value a comparison shows, in characters.
const shownLen = 120

// shown - a value as a comparison shows it, on one line.
func shown(v any) string {
	if v == nil {
		return ""
	}
	s := inline(v)
	if r := []rune(s); len(r) > shownLen {
		s = string(r[:shownLen]) + "..."
	}
	return s
}

// inline - a value on one line: a list in brackets, a mapping (an option of
// a list field) as its values.
func inline(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = inline(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ": " + inline(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}
