package transfer

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The SEO and breadcrumb rules: what is done with the content of a type,
// all of it or that with one of some terms in a field. The first that
// matches, by weight, is the one.

// RuleContent - the content a rule is for: ContentType's, and with a Field
// - that with one of Terms, or of those below them, in it.
type RuleContent struct {
	ContentType string    `yaml:"content_type"`
	Field       string    `yaml:"field,omitempty"`
	Terms       []TermRef `yaml:"terms,flow,omitempty"`

	// key - the rule's name among the entries: its content in words
	// (File.nameThings).
	key string
}

// name - the content in words: article, article: field_tags news, sport.
func (r *RuleContent) name() string {
	if r.Field == "" {
		return r.ContentType
	}
	slugs := make([]string, len(r.Terms))
	for i, t := range r.Terms {
		slugs[i] = t.Slug
	}
	return r.ContentType + ": " + r.Field + " " + strings.Join(slugs, ", ")
}

// normalize - File.normalize of a rule's content: the terms are a set.
func (r *RuleContent) normalize() {
	trim(&r.ContentType, &r.Field)
	slices.SortFunc(r.Terms, func(a, b TermRef) int { return strings.Compare(a.name(), b.name()) })
	r.Terms = slices.Compact(r.Terms)
}

// SEORule - the templates of some content's pages (entity.SEORuleDef).
type SEORule struct {
	RuleContent `yaml:",inline"`
	Title       string `yaml:"title,omitempty"`
	Description string `yaml:"description,omitempty"`
	Weight      int    `yaml:"weight,omitempty"`

	// record - the rule read from a site.
	record entity.SEORuleDef
}

// BreadcrumbRule - the menu's link some content's pages are below
// (entity.BreadcrumbRuleDef): Link - its name among the entries
// (MenuLink.key).
type BreadcrumbRule struct {
	RuleContent `yaml:",inline"`
	Link        string `yaml:"link"`
	Weight      int    `yaml:"weight,omitempty"`

	// record - the rule read from a site.
	record entity.BreadcrumbRuleDef
}

// seoRules, breadcrumbRules - what the file's rules are for.
func (f *File) seoRules() []*RuleContent {
	out := make([]*RuleContent, len(f.SEORules))
	for i := range f.SEORules {
		out[i] = &f.SEORules[i].RuleContent
	}
	return out
}

func (f *File) breadcrumbRules() []*RuleContent {
	out := make([]*RuleContent, len(f.Breadcrumbs))
	for i := range f.Breadcrumbs {
		out[i] = &f.Breadcrumbs[i].RuleContent
	}
	return out
}

// nameRules gives the rules their keys.
func nameRules(list []*RuleContent) {
	used := map[string]bool{}
	for _, r := range list {
		r.key = freeKey(r.name(), func(k string) bool { return used[k] })
		used[r.key] = true
	}
}

// alignRules gives the rules of a file the keys of the same here: those for
// the same content - first the one that does the same with it (does, by
// their places in the lists), then any; else one that does the same with
// other terms of the field.
func alignRules(here, file []*RuleContent, does func(h, f int) bool) {
	found, taken := make([]bool, len(file)), make([]bool, len(here))
	for _, same := range []func(h, f int) bool{
		func(h, f int) bool { return here[h].name() == file[f].name() && does(h, f) },
		func(h, f int) bool { return here[h].name() == file[f].name() },
		func(h, f int) bool {
			return here[h].ContentType == file[f].ContentType && here[h].Field == file[f].Field && does(h, f)
		},
	} {
		for f := range file {
			for h := range here {
				if !found[f] && !taken[h] && same(h, f) {
					file[f].key, found[f], taken[h] = here[h].key, true, true
				}
			}
		}
	}
	used := map[string]bool{}
	for _, r := range here {
		used[r.key] = true
	}
	for f, r := range file {
		if !found[f] {
			r.key = freeKey(r.name(), func(k string) bool { return used[k] })
			used[r.key] = true
		}
	}
}

// alignRules brings the file's rules to those of the site h; links - the
// names here of the menus' links named otherwise in the file.
func (f *File) alignRules(h *File, links map[string]string) {
	for i := range f.Breadcrumbs {
		if name, ok := links[f.Breadcrumbs[i].Link]; ok {
			f.Breadcrumbs[i].Link = name
		}
	}
	alignRules(h.seoRules(), f.seoRules(), func(a, b int) bool {
		return h.SEORules[a].Title == f.SEORules[b].Title && h.SEORules[a].Description == f.SEORules[b].Description
	})
	alignRules(h.breadcrumbRules(), f.breadcrumbRules(), func(a, b int) bool { return h.Breadcrumbs[a].Link == f.Breadcrumbs[b].Link })
}

// ruleContent - what a rule is for by its record: the field and the terms
// by name, "" or why there is nothing it would match.
func (h *snapshot) ruleContent(contentType string, fieldStorageID int, termIDs []int) (RuleContent, string) {
	r := RuleContent{ContentType: contentType}
	if _, ok := h.types[contentType]; !ok {
		return r, i18n.N("the rule: its content type is deleted")
	}
	if fieldStorageID == 0 {
		return r, ""
	}
	r.Field = h.storageName(fieldStorageID)
	if _, ok := h.typeFields[typeFieldName(contentType, r.Field)]; !ok {
		return r, i18n.N("the rule: its field is gone from the content type")
	}
	for _, id := range termIDs {
		if t, ok := h.termRefs[id]; ok {
			r.Terms = append(r.Terms, t)
		}
	}
	if len(r.Terms) == 0 {
		return r, i18n.N("the rule: it has no terms, so it matches nothing")
	}
	r.normalize()
	return r, ""
}

// readSEORules, readBreadcrumbs read the rules, in their order; one that
// matches nothing is told, not put in.
func (s *Site) readSEORules(ctx context.Context, h *snapshot) error {
	list, err := s.seo.Rules(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		r, lost := h.ruleContent(d.ContentType, d.FieldStorageIDValue(), d.TermIDList())
		if lost != "" {
			h.leaveOut(SectionSEO, r.name(), lost)
			continue
		}
		h.file.SEORules = append(h.file.SEORules, SEORule{RuleContent: r, Title: d.TitleTemplate, Description: d.DescriptionTemplate, Weight: d.Weight, record: d})
	}
	nameRules(h.file.seoRules())
	for _, r := range h.file.SEORules {
		h.seoRules[r.key] = r.record
	}
	return nil
}

func (s *Site) readBreadcrumbs(ctx context.Context, h *snapshot) error {
	list, err := s.breadcrumbs.Rules(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		r, lost := h.ruleContent(d.ContentType, d.FieldStorageIDValue(), d.TermIDList())
		link, ok := nameByID(h.links, d.MenuLinkID, func(l entity.MenuLinkDef) int { return l.ID })
		if !ok && lost == "" {
			lost = i18n.N("the rule: its menu link is deleted")
		}
		if lost != "" {
			h.leaveOut(SectionBreadcrumbs, r.name(), lost)
			continue
		}
		h.file.Breadcrumbs = append(h.file.Breadcrumbs, BreadcrumbRule{RuleContent: r, Link: link, Weight: d.Weight, record: d})
	}
	nameRules(h.file.breadcrumbRules())
	for _, r := range h.file.Breadcrumbs {
		h.breadcrumbs[r.key] = r.record
	}
	return nil
}

// checkRule - the rule's content is there, or the file brings it.
func (c *comparison) checkRule(p *Messages, r *RuleContent) {
	if !c.hasPages(r.ContentType) {
		p.add(i18n.Errorf("no content type \"@name\"", "@name", r.ContentType))
		return
	}
	if r.Field == "" {
		if len(r.Terms) > 0 {
			p.add(i18n.Errorf("terms of no field"))
		}
		return
	}
	if t, _ := c.fieldType(r.Field); t != entity.FieldTypeTaxonomy || !c.available(KindTypeField, typeFieldName(r.ContentType, r.Field)) {
		p.add(i18n.Errorf("no field of terms \"@name\" on the content type", "@name", r.Field))
		return
	}
	if len(r.Terms) == 0 {
		p.add(i18n.Errorf("no terms: it matches nothing"))
	}
	vocabulary := c.vocabularyOf(r.Field)
	for _, t := range r.Terms {
		if t.Vocabulary != vocabulary {
			p.add(i18n.Errorf("the field's terms are of the vocabulary \"@here\", not \"@file\"", "@here", vocabulary, "@file", t.Vocabulary))
		} else {
			c.checkTermRef(p, t)
		}
	}
}

// vocabularyOf - the vocabulary of the field of terms once the file is
// applied.
func (c *comparison) vocabularyOf(field string) string {
	if c.brought(KindField, field) {
		name, _ := c.in[entryKey{KindField, field}].value.(*Field).Settings["vocabulary"].(string)
		return name
	}
	storage := c.here.storages[field]
	name, _ := c.here.vocabularyName(storage.VocabularyID())
	return name
}

func (c *comparison) checkSEORule(p *Messages, v *SEORule) {
	c.checkRule(p, &v.RuleContent)
	if v.Title+v.Description == "" {
		p.add(i18n.Errorf("neither a title nor a description"))
	}
}

func (c *comparison) checkBreadcrumb(p *Messages, v *BreadcrumbRule) {
	c.checkRule(p, &v.RuleContent)
	switch _, inFile := c.in[entryKey{KindMenuLink, v.Link}]; {
	case c.available(KindMenuLink, v.Link):
	case inFile:
		p.add(i18n.Errorf("the menu link \"@name\" can't be applied", "@name", v.Link))
	default:
		p.add(i18n.Errorf("no menu link \"@name\"", "@name", v.Link))
	}
}

// ruleIDs - the field and the terms of the rule's content, as the site
// keeps them.
func (w *writer) ruleIDs(r *RuleContent) (fieldStorageID *int, termIDs string) {
	if r.Field == "" {
		return nil, ""
	}
	ids := make([]string, len(r.Terms))
	for i, t := range r.Terms {
		ids[i] = strconv.Itoa(w.here.terms[t.name()].ID)
	}
	id := w.here.storages[r.Field].ID
	return &id, strings.Join(ids, ",")
}

func (w *writer) saveSEORule(ctx context.Context, e entry) error {
	v := e.value.(*SEORule)
	d, ok := w.here.seoRules[v.key]
	d.ContentType, d.TitleTemplate, d.DescriptionTemplate = v.ContentType, v.Title, v.Description
	d.FieldStorageID, d.TermIDs = w.ruleIDs(&v.RuleContent)
	if !ok {
		// It is put at the end; its place is set below.
		created, err := w.site.seo.CreateRule(ctx, d)
		if err != nil {
			return err
		}
		d = *created
		w.here.seoRules[v.key] = d
	}
	d.Weight = v.Weight
	return w.site.seo.UpdateRule(ctx, d)
}

func (w *writer) saveBreadcrumb(ctx context.Context, e entry) error {
	v := e.value.(*BreadcrumbRule)
	d, ok := w.here.breadcrumbs[v.key]
	d.ContentType, d.MenuLinkID = v.ContentType, w.here.links[v.Link].ID
	d.FieldStorageID, d.TermIDs = w.ruleIDs(&v.RuleContent)
	if !ok {
		created, err := w.site.breadcrumbs.CreateRule(ctx, d)
		if err != nil {
			return err
		}
		d = *created
		w.here.breadcrumbs[v.key] = d
	}
	d.Weight = v.Weight
	_, err := w.site.breadcrumbs.UpdateRule(ctx, d)
	return err
}
