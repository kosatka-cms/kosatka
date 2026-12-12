package transfer

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/embedtag"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// normalizeViews - normalize for the Views: their texts as the admin's forms
// save them.
func (f *File) normalizeViews() {
	config := func(c *ViewConfig) {
		if s := c.Settings; s != nil {
			trim(&s.OverflowHeader, &s.CSS, &s.GroupBy, &s.GlossaryField)
			s.Header, s.Footer = htmlsanitize.SanitizeAdmin(s.Header), htmlsanitize.SanitizeAdmin(s.Footer)
			s.RowTemplate = strings.TrimSpace(htmlsanitize.SanitizeAdminRowTemplate(s.RowTemplate))
		}
		for i := range c.Filters {
			r := &c.Filters[i]
			trim(&r.Field, &r.In, &r.Builtin, &r.Value, &r.Exposed, &r.ExposedLabel)
		}
		for i := range c.Sorts {
			r := &c.Sorts[i]
			trim(&r.Field, &r.Builtin, &r.Exposed, &r.ExposedLabel)
		}
		for i := range c.Fields {
			r := &c.Fields[i]
			trim(&r.Field, &r.Builtin, &r.Label, &r.CSSClass, &r.Fallback)
			r.Rewrite = htmlsanitize.SanitizeAdmin(r.Rewrite)
		}
	}
	for i := range f.Views {
		v := &f.Views[i]
		trim(&v.Name, &v.Label)
		config(&v.ViewConfig)
	}
	for i := range f.ViewDisplays {
		v := &f.ViewDisplays[i]
		trim(&v.Name, &v.Label, &v.View, &v.MetaTitle, &v.MetaDescription, &v.Title)
		v.Path = strings.Trim(strings.TrimSpace(v.Path), "/")
		v.TabPath = strings.ToLower(strings.Trim(strings.TrimSpace(v.TabPath), "/"))
		v.Template = strings.ToLower(strings.TrimSpace(v.Template))
		slices.Sort(v.ContentTypes)
		slices.Sort(v.Vocabularies)
		config(&v.ViewConfig)
	}
}

// fitFields clears the options of the Views' fields their field's type
// (typeOf) doesn't have, as the engine does when a field is saved.
func (f *File) fitFields(typeOf func(field string) (entity.ContentTypeFieldType, bool)) {
	fit := func(c *ViewConfig) {
		for i := range c.Fields {
			r := &c.Fields[i]
			typ, ok := entity.ContentTypeFieldType(""), true
			if r.Field != "" {
				typ, ok = typeOf(r.Field)
			}
			d := entity.ViewFieldDef{
				BuiltinField: entity.ViewFieldBuiltinField(r.Builtin), ImageStyle: r.ImageStyle, ImageDisplay: r.Images, DateFormat: r.DateFormat,
				TagFormat: r.Tags, Formatter: r.Formatter, Layout: r.Layout, LinkTo: r.LinkTo,
			}
			if !ok || views.IsModuleKey(r.Builtin) || views.FitField(&d, typ) != nil {
				continue
			}
			r.ImageStyle, r.Images, r.DateFormat, r.Tags, r.Formatter, r.Layout, r.LinkTo =
				d.ImageStyle, d.ImageDisplay, d.DateFormat, d.TagFormat, d.Formatter, d.Layout, d.LinkTo
		}
	}
	for i := range f.Views {
		fit(&f.Views[i].ViewConfig)
	}
	for i := range f.ViewDisplays {
		fit(&f.ViewDisplays[i].ViewConfig)
	}
}

// displayTypes, displayStyles - what a display may be.
var (
	displayTypes = []entity.ViewDisplayType{entity.ViewDisplayTypePage, entity.ViewDisplayTypeBlock, entity.ViewDisplayTypeAttachment,
		entity.ViewDisplayTypeTerm, entity.ViewDisplayTypeUserTab}
	displayStyles = []entity.ViewDisplayStyle{entity.ViewDisplayStyleGrid, entity.ViewDisplayStyleList, entity.ViewDisplayStyleTable, entity.ViewDisplayStyleCarousel}
)

func checkBase(p *problemList, b entity.ViewBaseEntity) {
	if b != entity.ViewBaseEntityContent && b != entity.ViewBaseEntityComment {
		p.add("base %q: content or comment", b)
	}
}

func (c *comparison) checkView(ctx context.Context, p *problemList, v *View, isNew bool) error {
	checkBase(p, v.Base)
	if !isNew && baseOf(c.here.views[v.Name]) != v.Base {
		p.add("one lists %s, the other %s", baseName(baseOf(c.here.views[v.Name])), baseName(v.Base))
	}
	if isNew && !slices.ContainsFunc(c.entries, func(e entry) bool {
		return e.kind == KindDisplay && e.owner == v.Name && len(c.refused[e.entryKey]) == 0
	}) {
		p.add("none of its displays can be applied")
	}
	return c.checkViewConfig(ctx, p, v.ViewConfig, nil)
}

// checkDisplay - the display named name is there, or the file brings it,
// and is of the type wanted.
func (c *comparison) checkDisplay(p *problemList, name string, want entity.ViewDisplayType) {
	e, inFile := c.all[entryKey{KindDisplay, name}]
	if !inFile && autoName.MatchString(name) {
		// Another site's number: the View here may be any.
		p.add("the file doesn't tell which View %q is: export it with the views", name)
		return
	}
	if !c.available(KindDisplay, name) {
		p.add("no view display %q", name)
		return
	}
	typ := c.here.displays[name].DisplayType
	if inFile && c.brought(KindDisplay, name) {
		typ = e.value.(*ViewDisplay).Type
	}
	if want != "" && typ != want {
		p.add("the view display %q is of the type %s, not %s", name, typ, want)
	}
}

func (c *comparison) checkViewDisplay(ctx context.Context, p *problemList, v *ViewDisplay, isNew bool) error {
	if isNew && !machineName.MatchString(v.Name) {
		p.add(badName)
	}
	checkBase(p, v.Base)
	here := c.here.displays[v.Name]
	if !isNew && baseOf(here) != v.Base {
		p.add("one lists %s, the other %s", baseName(baseOf(here)), baseName(v.Base))
	}
	if !slices.Contains(displayTypes, v.Type) {
		p.add("type %q: one of %q", v.Type, displayTypes)
	}
	if v.View != "" {
		c.checkGroup(p, v, here)
	}
	for _, f := range v.Follows {
		switch {
		case v.View == "":
			p.add("follows: the display is in no View of several")
		case !slices.Contains([]string{followSettings, followFilters, followSorts, followFields}, f):
			p.add("follows %q: settings, filters, sorts or fields", f)
		}
	}
	if err := c.checkPath(ctx, p, v, here); err != nil {
		return err
	}
	if v.Type == entity.ViewDisplayTypeUserTab {
		c.checkTab(p, v)
	}
	if !views.ValidThemeTemplate(v.Template) {
		p.add("template %q: lowercase Latin letters, digits and _", v.Template)
	}
	for _, name := range v.Vocabularies {
		if !c.available(KindVocabulary, name) {
			p.add("no vocabulary %q", name)
		}
	}
	return c.checkViewConfig(ctx, p, v.ViewConfig, v.Follows)
}

// checkGroup - the View the display v is in: there, or brought, of the same
// base; here - the display on the site.
func (c *comparison) checkGroup(p *problemList, v *ViewDisplay, here entity.ViewDisplayDef) {
	if !c.available(KindView, v.View) {
		p.add("its view can't be applied")
		return
	}
	base := baseOf(c.here.views[v.View])
	if e, ok := c.in[entryKey{KindView, v.View}]; ok {
		base = e.value.(*View).Base
	}
	if base != v.Base {
		p.add("it lists %s, its view %s", baseName(v.Base), baseName(base))
	}
	if here.ViewID != nil && *here.ViewID != c.here.views[v.View].ViewIDValue() {
		p.add("here it is a display of another view")
	}
}

// checkPath - a page's address: valid, no other display's, no content's or
// term's; here - the display on the site.
func (c *comparison) checkPath(ctx context.Context, p *problemList, v *ViewDisplay, here entity.ViewDisplayDef) error {
	if !v.Type.HasURL() {
		if v.Path != "" {
			p.add("path: only a page has one")
		}
		return nil
	}
	if v.Path == "" {
		p.add("a page without a path")
		return nil
	}
	if err := views.CheckURLArgument(v.Path); err != nil {
		p.add("path %q: %v", v.Path, err)
		return nil
	}
	if v.Path == here.URLPath {
		return nil
	}
	for name, d := range c.here.displays {
		if name != v.Name && d.URLPath == v.Path {
			if e, ok := c.in[entryKey{KindDisplay, name}]; ok && c.brought(KindDisplay, name) && e.value.(*ViewDisplay).Path != v.Path {
				p.add("the view display %s has its address %q until the file moves it: apply the file once more then", name, v.Path)
			} else {
				p.add("the view display %s here has its address %q", name, v.Path)
			}
			return nil
		}
	}
	for _, e := range c.entries {
		if o, ok := e.value.(*ViewDisplay); ok && o.Name < v.Name && o.Path == v.Path && len(c.refused[e.entryKey]) == 0 {
			p.add("the view display %s in the file has its address %q", o.Name, v.Path)
			return nil
		}
	}
	owner, err := c.site.addressOwner(ctx, v.Path)
	if err != nil {
		return err
	}
	if owner != "" {
		p.add("its address %q is %s here", v.Path, owner)
	}
	return nil
}

// checkTab - a profile tab: a valid address, no other tab's.
func (c *comparison) checkTab(p *problemList, v *ViewDisplay) {
	if !views.ValidProfileTabPath(v.TabPath) {
		p.add("tab_path %q: lowercase Latin letters, digits and -, not a tab of the engine's", v.TabPath)
	}
	if v.TabAccess != entity.ViewProfileTabAccessAll && v.TabAccess != entity.ViewProfileTabAccessOwner {
		p.add("tab_access %q: all or owner", v.TabAccess)
	}
	for name, d := range c.here.displays {
		if name != v.Name && d.DisplayType == entity.ViewDisplayTypeUserTab && d.ProfileTabPath == v.TabPath {
			p.add("the view display %s here has the tab %q", name, v.TabPath)
		}
	}
	for _, e := range c.entries {
		if o, ok := e.value.(*ViewDisplay); ok && o.Name < v.Name && o.Type == v.Type && o.TabPath == v.TabPath && len(c.refused[e.entryKey]) == 0 {
			p.add("the view display %s in the file has the tab %q", o.Name, v.TabPath)
		}
	}
}

// checkViewConfig checks a display's settings, filters, sorts and fields;
// follows - those it has none of its own.
func (c *comparison) checkViewConfig(ctx context.Context, p *problemList, v ViewConfig, follows []string) error {
	for _, own := range []struct {
		name string
		has  bool
	}{{followSettings, v.Settings != nil}, {followFilters, len(v.Filters) > 0}, {followSorts, len(v.Sorts) > 0}, {followFields, len(v.Fields) > 0}} {
		if own.has && slices.Contains(follows, own.name) {
			p.add("%s: both its own and its view's", own.name)
		}
	}
	if v.Settings != nil {
		c.checkViewSettings(p, v.Settings)
	} else if !slices.Contains(follows, followSettings) {
		p.add("no settings")
	}
	exposed := map[string]bool{}
	for _, f := range v.Filters {
		if err := c.checkFilter(ctx, p, f); err != nil {
			return err
		}
		if f.Exposed != "" && exposed[f.Exposed] {
			p.add("filter %s: exposed %q is another filter's too", f.target(), f.Exposed)
		}
		exposed[f.Exposed] = true
	}
	clear(exposed)
	for _, s := range v.Sorts {
		c.checkSort(p, s)
		if s.Exposed != "" && exposed[s.Exposed] {
			p.add("sort %s: exposed %q is another sort's too", s.target(), s.Exposed)
		}
		exposed[s.Exposed] = true
	}
	for _, f := range v.Fields {
		c.checkShownField(p, f)
	}
	return nil
}

func (c *comparison) checkViewSettings(p *problemList, s *ViewSettings) {
	if !slices.Contains(displayStyles, s.Style) {
		p.add("style %q: one of %q", s.Style, displayStyles)
	}
	if s.Columns < 1 || s.PageSize < 1 || s.Skip < 0 || s.OverflowAfter < 0 || s.Carousel.Slides < 1 {
		p.add("columns, page_size and the carousel's slides: from 1, skip and overflow_after: not negative")
	}
	if s.Carousel.Effect != "slide" && s.Carousel.Effect != "fade" {
		p.add("the carousel's effect %q: slide or fade", s.Carousel.Effect)
	}
	if s.GlossaryField != "" {
		if t, ok := c.availableField(s.GlossaryField); !ok || !views.GlossaryFieldType(t) {
			p.add("glossary_field: no text field %q", s.GlossaryField)
		}
	}
	if s.Carousel.LinkField != "" {
		if _, ok := c.availableField(s.Carousel.LinkField); !ok {
			p.add("the carousel's link_field: no field %q", s.Carousel.LinkField)
		}
	}
	if !entity.ValidViewGroupDateFormat(s.GroupDates) {
		p.add("group_dates %q: year, month or day", s.GroupDates)
	}
	if strings.Contains(strings.ToLower(s.CSS), "</style") {
		p.add("css: it closes its <style>")
	}
}

// availableField - the type of the field named name, there or brought by
// the file.
func (c *comparison) availableField(name string) (entity.ContentTypeFieldType, bool) {
	if !c.available(KindField, name) {
		return "", false
	}
	return c.fieldType(name)
}

// rowTarget - the type of the field a View's row is by, "" for a builtin;
// false - there is no such field, or the row names both or none.
func (c *comparison) rowTarget(p *problemList, what, field, builtin string) (entity.ContentTypeFieldType, bool) {
	if (field == "") == (builtin == "") {
		p.add("%s: one of field and builtin", what)
		return "", false
	}
	if field == "" {
		return "", true
	}
	t, ok := c.availableField(field)
	if !ok {
		p.add("%s: no field %q", what, field)
	}
	return t, ok
}

func (c *comparison) checkFilter(ctx context.Context, p *problemList, f ViewFilter) error {
	what := "filter " + f.target()
	typ, ok := c.rowTarget(p, what, f.Field, f.Builtin)
	if !ok {
		return nil
	}
	if f.Exposed != "" {
		if err := views.ValidExposedParam(f.Exposed); err != nil {
			p.add("%s: %v", what, err)
		}
	}
	// A module's criterion: the module checks it, when it is on.
	if views.IsModuleKey(f.Builtin) {
		return nil
	}
	if f.In != "" && !c.inBlocks(f.In, f.Field) {
		p.add("%s: the blocks of %q have no field %q", what, f.In, f.Field)
	}
	def := entity.ViewFilterDef{
		BuiltinField: entity.ViewFilterBuiltinField(f.Builtin), Operator: f.Operator, Value: f.Value,
		ValueIsRelative: f.Relative, Contextual: f.Contextual, Exposed: f.Exposed != "", ExposedParam: f.Exposed,
	}
	if err := views.CheckFilter(def, typ); err != nil {
		p.add("%s: %v", what, err)
	}
	switch {
	case len(f.Terms) > 0 && typ != entity.FieldTypeTaxonomy:
		p.add("%s: terms are a term field's", what)
	case len(f.Users) > 0 && !userBuiltin(f.Builtin):
		p.add("%s: users are an author's", what)
	case f.Vocabulary != "" && !vocabularyBuiltin(f.Builtin):
		p.add("%s: it compares with no vocabulary", what)
	case f.Value != "" && (typ == entity.FieldTypeTaxonomy || userBuiltin(f.Builtin) || vocabularyBuiltin(f.Builtin)):
		p.add("%s: value: name terms, users or vocabulary", what)
	}
	for _, t := range f.Terms {
		if !c.available(KindTerm, t.name()) {
			p.add("%s: no term %q in the vocabulary %q: export it with -terms %s", what, t.Slug, t.Vocabulary, t.Vocabulary)
		}
	}
	if f.Vocabulary != "" && !c.available(KindVocabulary, f.Vocabulary) {
		p.add("%s: no vocabulary %q", what, f.Vocabulary)
	}
	for _, name := range f.Users {
		id, err := c.site.userID(ctx, name)
		if err != nil {
			return err
		}
		if id == 0 {
			p.add("%s: no account %q", what, name)
		}
	}
	return nil
}

// inBlocks - a field set of the blocks field named blocks has the field.
func (c *comparison) inBlocks(blocks, field string) bool {
	if t, ok := c.availableField(blocks); !ok || t != entity.FieldTypeBlocks {
		return false
	}
	sets := c.here.storages[blocks].BlockTypes()
	if e, ok := c.in[entryKey{KindField, blocks}]; ok && c.brought(KindField, blocks) {
		sets = names(e.value.(*Field).Settings, "block_types")
	}
	return slices.ContainsFunc(sets, func(set string) bool {
		return slices.ContainsFunc(c.fieldsOf(set), func(f entity.FieldInstanceDef) bool { return f.MachineName == field })
	})
}

func (c *comparison) checkSort(p *problemList, s ViewSort) {
	what := "sort " + s.target()
	typ, ok := c.rowTarget(p, what, s.Field, s.Builtin)
	if !ok {
		return
	}
	if s.Direction != "asc" && s.Direction != "desc" {
		p.add("%s: direction %q: asc or desc", what, s.Direction)
	}
	if s.Exposed != "" {
		if err := views.ValidSortExposure(s.Exposed, s.ExposedLabel); err != nil {
			p.add("%s: %v", what, err)
		}
	}
	if typ != "" && !views.SortableFieldType(typ) || typ == "" && !views.IsModuleKey(s.Builtin) && !views.SortBuiltinAllowed(entity.ViewSortBuiltin(s.Builtin)) {
		p.add("%s: views don't sort by it", what)
	}
}

func (c *comparison) checkShownField(p *problemList, f ViewField) {
	what := "field " + f.target()
	typ, ok := c.rowTarget(p, what, f.Field, f.Builtin)
	if !ok {
		return
	}
	if f.LinkTo != entity.ViewFieldLinkNone && f.LinkTo != entity.ViewFieldLinkContent && f.LinkTo != entity.ViewFieldLinkFile {
		p.add("%s: link_to %q: content or file", what, f.LinkTo)
	}
	if views.IsModuleKey(f.Builtin) {
		return
	}
	if err := views.FitField(&entity.ViewFieldDef{BuiltinField: entity.ViewFieldBuiltinField(f.Builtin)}, typ); err != nil {
		p.add("%s: %v", what, err)
	}
}

// addressOwner - what of the site's content has the address path ("" -
// nothing). The engine's own pages aren't known here.
func (s *Site) addressOwner(ctx context.Context, path string) (string, error) {
	n, err := s.contentAt(ctx, path)
	if err != nil {
		return "", err
	}
	if n.ID != 0 {
		return "a content item's", nil
	}
	t, err := s.taxonomy.TermBySlug(ctx, path)
	if entity.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if t.Vocabulary.PublicTermPages {
		return fmt.Sprintf("a term's of the vocabulary %s", t.Vocabulary.Slug), nil
	}
	return "", nil
}

// userID - the ID of the account named name; 0 - there is none.
func (s *Site) userID(ctx context.Context, name string) (int, error) {
	u, err := s.users.FindByUsername(ctx, name)
	if entity.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

// knownType - content of the type t is on the site, or will be.
func (c *comparison) knownType(t string) bool {
	return c.available(KindContentType, t) || entity.ModuleNodeTypeLabels()[t] != ""
}

// hasPages - content of the type t is on the site, or will be: a page of its
// own, not a field set.
func (c *comparison) hasPages(t string) bool { return c.knownType(t) && !c.isFieldSet(t) }

// displayWarnings - what to know before saving the display v over was (nil
// - none).
func (c *comparison) displayWarnings(was, v *ViewDisplay) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if note := c.renamedNote(v.Name, was == nil); note != "" {
		out = append(out, note)
	}
	if v.Unpublished {
		add("there it has changes not published yet: here they are published")
	}
	if was != nil {
		if was.Unpublished {
			add("its changes not published here yet are replaced")
		}
		if was.Path != v.Path && was.Path != "" {
			add("its address changes: /%s is no longer there", was.Path)
		}
	}
	for _, t := range v.ContentTypes {
		if !c.knownType(t) {
			add("no content type %q here to attach it to", t)
		}
	}
	return append(out, c.configWarnings(v.ViewConfig)...)
}

// viewWarnings - displayWarnings for a View of several displays.
func (c *comparison) viewWarnings(was, v *View) []string {
	out := c.configWarnings(v.ViewConfig)
	if was != nil && slices.ContainsFunc(c.here.file.ViewDisplays, func(d ViewDisplay) bool { return d.View == v.Name && d.Unpublished && len(d.Follows) > 0 }) {
		out = append(out, "its displays that follow it are published again, with their changes not published yet")
	}
	return out
}

// configWarnings - what of a display's filters, sorts and fields won't work
// here.
func (c *comparison) configWarnings(v ViewConfig) []string {
	var out []string
	add := func(format string, args ...any) {
		if s := fmt.Sprintf(format, args...); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if s := v.Settings; s != nil {
		out = append(out, c.embedWarnings(s.Header+"\n"+s.Footer)...)
	}
	module := func(key string) {
		if name, _, ok := strings.Cut(key, "."); ok && slices.Contains(c.missingModules, name) {
			add("%s does nothing until the module %s is on", key, name)
		}
	}
	for _, f := range v.Filters {
		module(f.Builtin)
		if typeBuiltin(f.Builtin) && f.Exposed == "" {
			for _, t := range trimmedList(f.Value) {
				if !c.knownType(t) {
					add("filter %s: no content type %q here", f.Builtin, t)
				}
			}
		}
	}
	for _, s := range v.Sorts {
		module(s.Builtin)
	}
	for _, f := range v.Fields {
		module(f.Builtin)
		if f.ImageStyle != "" && !c.available(KindImageStyle, f.ImageStyle) {
			add("field %s: no image style %q here", f.target(), f.ImageStyle)
		}
		if f.DateFormat != "" && !c.available(KindDateFormat, f.DateFormat) {
			add("field %s: no date format %q here: dates show in the default one", f.target(), f.DateFormat)
		}
	}
	return out
}

// embedWarnings - the Views and blocks the text shows ([[view:…]],
// [[block:…]]) that won't be found here.
func (c *comparison) embedWarnings(text string) []string {
	var out []string
	embedtag.Replace(text, func(t embedtag.Tag) (string, bool) {
		missing := false
		switch t.Kind {
		case service.EmbedView:
			_, inFile := c.all[entryKey{KindDisplay, t.Name}]
			missing = !inFile && autoName.MatchString(t.Name) || !c.available(KindDisplay, t.Name)
		case service.EmbedBlock:
			missing = !c.available(KindBlock, t.Name)
		}
		if note := fmt.Sprintf("%s in its text shows nothing here: the site hasn't it, nor does the file", t); missing && !slices.Contains(out, note) {
			out = append(out, note)
		}
		return "", false
	})
	return out
}
