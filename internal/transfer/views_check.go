package transfer

import (
	"context"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/embedtag"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// normalizeViews - normalize for the Views: their texts as the admin's forms
// save them.
func (f *File) normalizeViews() {
	config := func(c *ViewConfig) {
		if s := c.Settings; s != nil {
			trim(&s.OverflowHeader, &s.CSS, &s.GroupBy, &s.GlossaryField, &s.EachDate)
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

func checkBase(p *Messages, b entity.ViewBaseEntity) {
	if b != entity.ViewBaseEntityContent && b != entity.ViewBaseEntityComment && b != entity.ViewBaseEntityTerm {
		p.add(i18n.Errorf("base \"@value\": content, comment or term", "@value", b))
	}
}

func (c *comparison) checkView(ctx context.Context, p *Messages, v *View, isNew bool) error {
	checkBase(p, v.Base)
	if !isNew && baseOf(c.here.views[v.Name]) != v.Base {
		p.add(i18n.Errorf("one lists @here, the other @file", "@here", baseName(baseOf(c.here.views[v.Name])), "@file", baseName(v.Base)))
	}
	if isNew && !slices.ContainsFunc(c.entries, func(e entry) bool {
		return e.kind == KindDisplay && e.owner == v.Name && len(c.refused[e.entryKey]) == 0
	}) {
		p.add(i18n.Errorf("none of its displays can be applied"))
	}
	return c.checkViewConfig(ctx, p, v.ViewConfig, v.Base, nil)
}

// checkDisplay - the display named name is there, or the file brings it,
// and is of the type wanted.
func (c *comparison) checkDisplay(p *Messages, name string, want entity.ViewDisplayType) {
	e, inFile := c.all[entryKey{KindDisplay, name}]
	if !inFile && autoName.MatchString(name) {
		// Another site's number: the View here may be any.
		p.add(i18n.Errorf("the file doesn't tell which View \"@name\" is: export it with the views", "@name", name))
		return
	}
	if !c.available(KindDisplay, name) {
		p.add(i18n.Errorf("no view display \"@name\"", "@name", name))
		return
	}
	typ := c.here.displays[name].DisplayType
	if inFile && c.brought(KindDisplay, name) {
		typ = e.value.(*ViewDisplay).Type
	}
	if want != "" && typ != want {
		p.add(i18n.Errorf("the view display \"@name\" is of the type @type, not @wanted", "@name", name, "@type", typ, "@wanted", want))
	}
}

func (c *comparison) checkViewDisplay(ctx context.Context, p *Messages, v *ViewDisplay, isNew bool) error {
	if isNew && !machineName.MatchString(v.Name) {
		p.add(errMachineName)
	}
	checkBase(p, v.Base)
	here := c.here.displays[v.Name]
	if !isNew && baseOf(here) != v.Base {
		p.add(i18n.Errorf("one lists @here, the other @file", "@here", baseName(baseOf(here)), "@file", baseName(v.Base)))
	}
	if !slices.Contains(displayTypes, v.Type) {
		p.add(i18n.Errorf("type \"@value\": one of @list", "@value", v.Type, "@list", listed(displayTypes)))
	} else if !v.Base.AllowsDisplayType(v.Type) {
		p.add(i18n.Errorf("type \"@value\": a View of terms is a page or a block", "@value", v.Type))
	}
	if v.View != "" {
		c.checkGroup(p, v, here)
	}
	for _, f := range v.Follows {
		switch {
		case v.View == "":
			p.add(i18n.Errorf("follows: the display is in no View of several"))
		case !slices.Contains([]string{followSettings, followFilters, followSorts, followFields}, f):
			p.add(i18n.Errorf("follows \"@value\": settings, filters, sorts or fields", "@value", f))
		}
	}
	if err := c.checkPath(ctx, p, v, here); err != nil {
		return err
	}
	if v.Type == entity.ViewDisplayTypeUserTab {
		c.checkTab(p, v)
	}
	if !views.ValidThemeTemplate(v.Template) {
		p.add(i18n.Errorf("template \"@value\": lowercase Latin letters, digits and _", "@value", v.Template))
	}
	for _, name := range v.Vocabularies {
		if !c.available(KindVocabulary, name) {
			p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", name))
		}
	}
	return c.checkViewConfig(ctx, p, v.ViewConfig, v.Base, v.Follows)
}

// checkGroup - the View the display v is in: there, or brought, of the same
// base; here - the display on the site.
func (c *comparison) checkGroup(p *Messages, v *ViewDisplay, here entity.ViewDisplayDef) {
	if !c.available(KindView, v.View) {
		p.add(i18n.Errorf("its view can't be applied"))
		return
	}
	base := baseOf(c.here.views[v.View])
	if e, ok := c.in[entryKey{KindView, v.View}]; ok {
		base = e.value.(*View).Base
	}
	if base != v.Base {
		p.add(i18n.Errorf("it lists @own, its view @view", "@own", baseName(v.Base), "@view", baseName(base)))
	}
	if here.ViewID != nil && *here.ViewID != c.here.views[v.View].ViewIDValue() {
		p.add(i18n.Errorf("here it is a display of another view"))
	}
}

// checkPath - a page's address: valid, no other display's, no content's or
// term's; here - the display on the site.
func (c *comparison) checkPath(ctx context.Context, p *Messages, v *ViewDisplay, here entity.ViewDisplayDef) error {
	if !v.Type.HasURL() {
		if v.Path != "" {
			p.add(i18n.Errorf("path: only a page has one"))
		}
		return nil
	}
	if v.Path == "" {
		p.add(i18n.Errorf("a page without a path"))
		return nil
	}
	if err := views.CheckURLArgument(v.Path); err != nil {
		p.add(i18n.Errorf("path \"@value\": @error", "@value", v.Path, "@error", err))
		return nil
	}
	if v.Path == here.URLPath {
		return nil
	}
	for name, d := range c.here.displays {
		if name != v.Name && d.URLPath == v.Path {
			if e, ok := c.in[entryKey{KindDisplay, name}]; ok && c.brought(KindDisplay, name) && e.value.(*ViewDisplay).Path != v.Path {
				p.add(i18n.Errorf("the view display @name has its address \"@path\" until the file moves it: apply the file once more then", "@name", name, "@path", v.Path))
			} else {
				p.add(i18n.Errorf("the view display @name here has its address \"@path\"", "@name", name, "@path", v.Path))
			}
			return nil
		}
	}
	for _, e := range c.entries {
		if o, ok := e.value.(*ViewDisplay); ok && o.Name < v.Name && o.Path == v.Path && len(c.refused[e.entryKey]) == 0 {
			p.add(i18n.Errorf("the view display @name in the file has its address \"@path\"", "@name", o.Name, "@path", v.Path))
			return nil
		}
	}
	owner, err := c.site.addressOwner(ctx, v.Path)
	if err != nil {
		return err
	}
	if owner != nil {
		p.add(i18n.Errorf("its address \"@path\" is taken here: @owner", "@path", v.Path, "@owner", owner))
	}
	return nil
}

// checkTab - a profile tab: a valid address, no other tab's.
func (c *comparison) checkTab(p *Messages, v *ViewDisplay) {
	if !views.ValidProfileTabPath(v.TabPath) {
		p.add(i18n.Errorf("tab_path \"@value\": lowercase Latin letters, digits and -, not a tab of the engine's", "@value", v.TabPath))
	}
	if v.TabAccess != entity.ViewProfileTabAccessAll && v.TabAccess != entity.ViewProfileTabAccessOwner {
		p.add(i18n.Errorf("tab_access \"@value\": all or owner", "@value", v.TabAccess))
	}
	for name, d := range c.here.displays {
		if name != v.Name && d.DisplayType == entity.ViewDisplayTypeUserTab && d.ProfileTabPath == v.TabPath {
			p.add(i18n.Errorf("the view display @name here has the tab \"@path\"", "@name", name, "@path", v.TabPath))
		}
	}
	for _, e := range c.entries {
		if o, ok := e.value.(*ViewDisplay); ok && o.Name < v.Name && o.Type == v.Type && o.TabPath == v.TabPath && len(c.refused[e.entryKey]) == 0 {
			p.add(i18n.Errorf("the view display @name in the file has the tab \"@path\"", "@name", o.Name, "@path", v.TabPath))
		}
	}
}

// checkViewConfig checks a display's settings, filters, sorts and fields;
// follows - those it has none of its own.
func (c *comparison) checkViewConfig(ctx context.Context, p *Messages, v ViewConfig, base entity.ViewBaseEntity, follows []string) error {
	for _, own := range []struct {
		name string
		has  bool
	}{{followSettings, v.Settings != nil}, {followFilters, len(v.Filters) > 0}, {followSorts, len(v.Sorts) > 0}, {followFields, len(v.Fields) > 0}} {
		if own.has && slices.Contains(follows, own.name) {
			p.add(i18n.Errorf("@name: both its own and its view's", "@name", own.name))
		}
	}
	if v.Settings != nil {
		c.checkViewSettings(p, v.Settings)
		c.checkTermSettings(p, v.Settings, base)
	} else if !slices.Contains(follows, followSettings) {
		p.add(i18n.Errorf("no settings"))
	}
	// A View of terms has the terms' builtins, and they are its only; of
	// fields, its vocabularies' as filters and output, not sorts.
	ofTerms := base == entity.ViewBaseEntityTerm
	ofBase := func(what string, sort bool, field, builtin string) {
		fits := true
		switch {
		case builtin != "":
			fits = views.OfTerms(builtin) == ofTerms
		case field != "" && ofTerms:
			fits = !sort && c.vocabularyField(field)
		}
		if !fits {
			p.add(i18n.Errorf("@row: not one of what the View lists (@base)", "@row", what, "@base", baseName(base)))
		}
	}
	for _, f := range v.Filters {
		ofBase("filter "+f.target(), false, f.Field, f.Builtin)
		if ofTerms && f.In != "" {
			ofBase("filter "+f.target(), true, f.In, "")
		}
	}
	for _, s := range v.Sorts {
		ofBase("sort "+s.target(), true, s.Field, s.Builtin)
	}
	for _, f := range v.Fields {
		ofBase("field "+f.target(), false, f.Field, f.Builtin)
	}
	exposed := map[string]bool{}
	for _, f := range v.Filters {
		if err := c.checkFilter(ctx, p, f); err != nil {
			return err
		}
		if f.Exposed != "" && exposed[f.Exposed] {
			p.add(i18n.Errorf("filter @name: exposed \"@value\" is another filter's too", "@name", f.target(), "@value", f.Exposed))
		}
		exposed[f.Exposed] = true
	}
	clear(exposed)
	for _, s := range v.Sorts {
		c.checkSort(p, s)
		if s.Exposed != "" && exposed[s.Exposed] {
			p.add(i18n.Errorf("sort @name: exposed \"@value\" is another sort's too", "@name", s.target(), "@value", s.Exposed))
		}
		exposed[s.Exposed] = true
	}
	for _, f := range v.Fields {
		c.checkShownField(p, f)
	}
	return nil
}

// checkTermSettings - count_types and link_view are a View of terms':
// content types known once the file is applied, and a page display of
// content at a path without an argument (views.LinksTerms).
func (c *comparison) checkTermSettings(p *Messages, s *ViewSettings, base entity.ViewBaseEntity) {
	if base != entity.ViewBaseEntityTerm {
		if len(s.CountTypes) > 0 || s.LinkView != "" {
			p.add(i18n.Errorf("count_types and link_view: a View of terms' settings"))
		}
		return
	}
	for _, t := range s.CountTypes {
		if !c.hasPages(t) {
			p.add(i18n.Errorf("count_types: no content type \"@name\"", "@name", t))
		}
	}
	if s.LinkView == "" {
		return
	}
	if !c.available(KindDisplay, s.LinkView) {
		p.add(i18n.Errorf("link_view: no view display \"@name\"", "@name", s.LinkView))
		return
	}
	d := c.here.displays[s.LinkView]
	if e, ok := c.all[entryKey{KindDisplay, s.LinkView}]; ok && c.brought(KindDisplay, s.LinkView) {
		v := e.value.(*ViewDisplay)
		d = entity.ViewDisplayDef{DisplayType: v.Type, BaseEntity: v.Base, URLPath: v.Path}
	}
	// Enabled or not: a disabled list's terms link to their pages.
	d.Status = 1
	if !views.LinksTerms(d) {
		p.add(i18n.Errorf("link_view \"@name\": not a page of content at a path without an argument", "@name", s.LinkView))
	}
}

func (c *comparison) checkViewSettings(p *Messages, s *ViewSettings) {
	if !slices.Contains(displayStyles, s.Style) {
		p.add(i18n.Errorf("style \"@value\": one of @list", "@value", s.Style, "@list", listed(displayStyles)))
	}
	if s.Columns < 1 || s.PageSize < 1 || s.Skip < 0 || s.OverflowAfter < 0 || s.Carousel.Slides < 1 {
		p.add(i18n.Errorf("columns, page_size and the carousel's slides: from 1, skip and overflow_after: not negative"))
	}
	if s.Carousel.Effect != "slide" && s.Carousel.Effect != "fade" {
		p.add(i18n.Errorf("the carousel's effect \"@value\": slide or fade", "@value", s.Carousel.Effect))
	}
	if s.GlossaryField != "" {
		if t, ok := c.availableField(s.GlossaryField); !ok || !views.GlossaryFieldType(t) {
			p.add(i18n.Errorf("glossary_field: no text field \"@name\"", "@name", s.GlossaryField))
		}
	}
	if s.EachDate != "" {
		if t, ok := c.availableField(s.EachDate); !ok || t != entity.FieldTypeDate {
			p.add(i18n.Errorf("each_date: no date field \"@name\"", "@name", s.EachDate))
		}
	}
	if s.Carousel.LinkField != "" {
		if _, ok := c.availableField(s.Carousel.LinkField); !ok {
			p.add(i18n.Errorf("the carousel's link_field: no field \"@name\"", "@name", s.Carousel.LinkField))
		}
	}
	if !entity.ValidViewGroupDateFormat(s.GroupDates) {
		p.add(i18n.Errorf("group_dates \"@value\": year, month or day", "@value", s.GroupDates))
	}
	if strings.Contains(strings.ToLower(s.CSS), "</style") {
		p.add(i18n.Errorf("css: it closes its <style>"))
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
func (c *comparison) rowTarget(p *Messages, what, field, builtin string) (entity.ContentTypeFieldType, bool) {
	if (field == "") == (builtin == "") {
		p.add(i18n.Errorf("@row: one of field and builtin", "@row", what))
		return "", false
	}
	if field == "" {
		return "", true
	}
	t, ok := c.availableField(field)
	if !ok {
		p.add(i18n.Errorf("@row: no field \"@name\"", "@row", what, "@name", field))
	}
	return t, ok
}

func (c *comparison) checkFilter(ctx context.Context, p *Messages, f ViewFilter) error {
	what := "filter " + f.target()
	typ, ok := c.rowTarget(p, what, f.Field, f.Builtin)
	if !ok {
		return nil
	}
	if f.Exposed != "" {
		if err := views.ValidExposedParam(f.Exposed); err != nil {
			p.add(i18n.Errorf("@name: @error", "@name", what, "@error", err))
		}
	}
	def := entity.ViewFilterDef{
		BuiltinField: entity.ViewFilterBuiltinField(f.Builtin), Operator: f.Operator, Value: f.Value,
		ValueIsRelative: f.Relative, Contextual: f.Contextual, Exposed: f.Exposed != "", ExposedParam: f.Exposed,
	}
	_, moduleOn := views.ModuleFilter(f.Builtin)
	if moduleOn || !views.IsModuleKey(f.Builtin) {
		c.checkFilterFacets(p, what, f, def, typ)
	}
	// A module's criterion: the module checks it, when it is on.
	if views.IsModuleKey(f.Builtin) {
		return nil
	}
	if f.In != "" && !c.inComponents(f.In, f.Field) {
		p.add(i18n.Errorf("@row: the components of \"@components\" have no field \"@name\"", "@row", what, "@components", f.In, "@name", f.Field))
	}
	if err := views.CheckFilter(def, typ); err != nil {
		p.add(i18n.Errorf("@name: @error", "@name", what, "@error", err))
	}
	switch {
	case len(f.Terms) > 0 && typ != entity.FieldTypeTaxonomy:
		p.add(i18n.Errorf("@row: terms are a term field's", "@row", what))
	case len(f.Users) > 0 && !userBuiltin(f.Builtin):
		p.add(i18n.Errorf("@row: users are an author's", "@row", what))
	case f.Vocabulary != "" && !vocabularyBuiltin(f.Builtin):
		p.add(i18n.Errorf("@row: it compares with no vocabulary", "@row", what))
	case len(f.Vocabularies) > 0 && !vocabulariesBuiltin(f.Builtin):
		p.add(i18n.Errorf("@row: vocabularies are term_vocabulary's", "@row", what))
	case f.Value != "" && (typ == entity.FieldTypeTaxonomy || userBuiltin(f.Builtin) || vocabularyBuiltin(f.Builtin) || vocabulariesBuiltin(f.Builtin)):
		p.add(i18n.Errorf("@row: value: name terms, users or vocabulary", "@row", what))
	}
	for _, t := range f.Terms {
		if !c.available(KindTerm, t.name()) {
			p.add(i18n.Errorf("@row: @error", "@row", what, "@error", noTerm(t)))
		}
	}
	for _, name := range append([]string{f.Vocabulary}, f.Vocabularies...) {
		if name != "" && !c.available(KindVocabulary, name) {
			p.add(i18n.Errorf("@row: no vocabulary \"@name\"", "@row", what, "@name", name))
		}
	}
	for _, name := range f.Users {
		id, err := c.site.userID(ctx, name)
		if err != nil {
			return err
		}
		if id == 0 {
			p.add(i18n.Errorf("@row: no account \"@name\"", "@row", what, "@name", name))
		}
	}
	return nil
}

// inComponents - a field set of the components field named components has the field.
// checkFilterFacets checks what the exposed filter f (def, of a field of
// type typ) offers visitors beside its options: only those with results,
// their counts and pictures, a number's range.
func (c *comparison) checkFilterFacets(p *Messages, what string, f ViewFilter, def entity.ViewFilterDef, typ entity.ContentTypeFieldType) {
	choice := views.OffersChoice(def, typ)
	if f.FoundOnly && !choice {
		p.add(i18n.Errorf("@row: found_only: it offers visitors no choice", "@row", what))
	}
	if f.OptionCounts && !choice {
		p.add(i18n.Errorf("@row: option_counts: it offers visitors no choice", "@row", what))
	}
	if f.ShowRange && !views.ShowsRange(def, typ) {
		p.add(i18n.Errorf("@row: show_range: it isn't a number filter exposed to visitors", "@row", what))
	}
	if f.ShowSlider && !views.ShowsSlider(def, typ) {
		p.add(i18n.Errorf("@row: show_slider: it isn't a \"from\" or \"to\" number filter exposed to visitors", "@row", what))
	}
	switch {
	case f.OptionImage == "" && f.OptionImageStyle != "":
		p.add(i18n.Errorf("@row: option_image_style: no option_image", "@row", what))
	case f.OptionImage == "":
	case !views.OffersImages(def, typ):
		p.add(i18n.Errorf("@row: option_image: it offers visitors no terms", "@row", what))
	case !c.termImageField(f.Field, f.OptionImage):
		p.add(i18n.Errorf("@row: option_image: the vocabulary of \"@field\" has no image field \"@name\"", "@row", what, "@field", f.Field, "@name", f.OptionImage))
	}
}

// vocabularyField - field is a field of a vocabulary's field set once
// the file is applied: the file's sets, then the site's.
func (c *comparison) vocabularyField(field string) bool {
	var sets []string
	for _, e := range c.entries {
		if t, ok := e.value.(*ContentType); ok && t.Vocabulary != "" && c.brought(KindContentType, t.Name) {
			sets = append(sets, t.Name)
		}
	}
	for name, t := range c.here.types {
		if t.VocabularyID != 0 {
			sets = append(sets, name)
		}
	}
	return slices.ContainsFunc(sets, func(set string) bool {
		return slices.ContainsFunc(c.fieldsOf(set), func(f entity.FieldInstanceDef) bool { return f.MachineName == field })
	})
}

// termImageField - image is an image field of the vocabulary of the field
// of terms field, once the file is applied.
func (c *comparison) termImageField(field, image string) bool {
	vocabulary := c.vocabularyOf(field)
	if vocabulary == "" {
		return false
	}
	set := c.vocabularySet(vocabulary)
	return set != "" && slices.ContainsFunc(c.fieldsOf(set), func(f entity.FieldInstanceDef) bool {
		return f.MachineName == image && f.FieldType == entity.FieldTypeImage
	})
}

func (c *comparison) inComponents(components, field string) bool {
	if t, ok := c.availableField(components); !ok || t != entity.FieldTypeComponents {
		return false
	}
	sets := c.here.storages[components].ComponentTypes()
	if e, ok := c.in[entryKey{KindField, components}]; ok && c.brought(KindField, components) {
		sets = names(e.value.(*Field).Settings, "component_types")
	}
	return slices.ContainsFunc(sets, func(set string) bool {
		return slices.ContainsFunc(c.fieldsOf(set), func(f entity.FieldInstanceDef) bool { return f.MachineName == field })
	})
}

func (c *comparison) checkSort(p *Messages, s ViewSort) {
	what := "sort " + s.target()
	typ, ok := c.rowTarget(p, what, s.Field, s.Builtin)
	if !ok {
		return
	}
	if s.Direction != "asc" && s.Direction != "desc" {
		p.add(i18n.Errorf("@row: direction \"@value\": asc or desc", "@row", what, "@value", s.Direction))
	}
	if s.Exposed != "" {
		if err := views.ValidSortExposure(s.Exposed, s.ExposedLabel); err != nil {
			p.add(i18n.Errorf("@name: @error", "@name", what, "@error", err))
		}
	}
	if typ != "" && !views.SortableFieldType(typ) || typ == "" && !views.IsModuleKey(s.Builtin) && !views.SortBuiltinAllowed(entity.ViewSortBuiltin(s.Builtin)) {
		p.add(i18n.Errorf("@row: views don't sort by it", "@row", what))
	}
}

func (c *comparison) checkShownField(p *Messages, f ViewField) {
	what := "field " + f.target()
	typ, ok := c.rowTarget(p, what, f.Field, f.Builtin)
	if !ok {
		return
	}
	if f.LinkTo != entity.ViewFieldLinkNone && f.LinkTo != entity.ViewFieldLinkContent && f.LinkTo != entity.ViewFieldLinkFile {
		p.add(i18n.Errorf("@row: link_to \"@value\": content or file", "@row", what, "@value", f.LinkTo))
	}
	if views.IsModuleKey(f.Builtin) {
		return
	}
	if err := views.FitField(&entity.ViewFieldDef{BuiltinField: entity.ViewFieldBuiltinField(f.Builtin)}, typ); err != nil {
		p.add(i18n.Errorf("@name: @error", "@name", what, "@error", err))
	}
}

// addressOwner - what of the site's content has the address path (nil -
// nothing). The engine's own pages aren't known here.
func (s *Site) addressOwner(ctx context.Context, path string) (owner, err error) {
	n, err := s.contentAt(ctx, path)
	if err != nil {
		return nil, err
	}
	if n.ID != 0 {
		return i18n.Errorf("a content item"), nil
	}
	t, err := s.taxonomy.TermBySlug(ctx, path)
	if entity.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if t.Vocabulary.PublicTermPages {
		return i18n.Errorf("a term of the vocabulary @name", "@name", t.Vocabulary.Slug), nil
	}
	return nil, nil
}

// pathOwner - addressOwner for the Views' service.
func (s *Site) pathOwner(ctx context.Context, path string) (string, error) {
	owner, err := s.addressOwner(ctx, path)
	if owner == nil || err != nil {
		return "", err
	}
	return owner.Error(), nil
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
func (c *comparison) displayWarnings(was, v *ViewDisplay) Messages {
	var out Messages
	add := out.add
	if note := c.renamedNote(v.Name, was == nil); note != nil {
		add(note)
	}
	if v.Unpublished {
		add(i18n.Errorf("there it has changes not published yet: here they are published"))
	}
	if was != nil {
		if was.Unpublished {
			add(i18n.Errorf("its changes not published here yet are replaced"))
		}
		if was.Path != v.Path && was.Path != "" {
			add(i18n.Errorf("its address changes: /@path is no longer there", "@path", was.Path))
		}
	}
	for _, t := range v.ContentTypes {
		if !c.knownType(t) {
			add(i18n.Errorf("no content type \"@name\" here to attach it to", "@name", t))
		}
	}
	return append(out, c.configWarnings(v.ViewConfig)...)
}

// viewWarnings - displayWarnings for a View of several displays.
func (c *comparison) viewWarnings(was, v *View) Messages {
	out := c.configWarnings(v.ViewConfig)
	if was != nil && slices.ContainsFunc(c.here.file.ViewDisplays, func(d ViewDisplay) bool { return d.View == v.Name && d.Unpublished && len(d.Follows) > 0 }) {
		out.add(i18n.Errorf("its displays that follow it are published again, with their changes not published yet"))
	}
	return out
}

// configWarnings - what of a display's filters, sorts and fields won't work
// here.
func (c *comparison) configWarnings(v ViewConfig) Messages {
	var out Messages
	add := out.add
	if s := v.Settings; s != nil {
		out = append(out, c.embedWarnings(s.Header+"\n"+s.Footer)...)
	}
	module := func(key string) {
		if name, _, ok := strings.Cut(key, "."); ok && slices.Contains(c.missingModules, name) {
			add(i18n.Errorf("@name does nothing until the module @module is on", "@name", key, "@module", name))
		}
	}
	for _, f := range v.Filters {
		module(f.Builtin)
		if typeBuiltin(f.Builtin) && f.Exposed == "" {
			for _, t := range trimmedList(f.Value) {
				if !c.knownType(t) {
					add(i18n.Errorf("filter @name: no content type \"@type\" here", "@name", f.Builtin, "@type", t))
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
			add(i18n.Errorf("field @name: no image style \"@style\" here", "@name", f.target(), "@style", f.ImageStyle))
		}
		if f.DateFormat != "" && !c.available(KindDateFormat, f.DateFormat) {
			add(i18n.Errorf("field @name: no date format \"@format\" here: dates show in the default one", "@name", f.target(), "@format", f.DateFormat))
		}
	}
	return out
}

// embedWarnings - the Views and blocks the text shows ([[view:…]],
// [[block:…]]) that won't be found here.
func (c *comparison) embedWarnings(text string) Messages {
	var out Messages
	embedtag.Replace(text, func(t embedtag.Tag) (string, bool) {
		missing := false
		switch t.Kind {
		case service.EmbedView:
			_, inFile := c.all[entryKey{KindDisplay, t.Name}]
			missing = !inFile && autoName.MatchString(t.Name) || !c.available(KindDisplay, t.Name)
		case service.EmbedBlock:
			missing = !c.available(KindBlock, t.Name)
		}
		if missing {
			out.add(i18n.Errorf("@tag in its text shows nothing here: the site hasn't it, nor does the file", "@tag", t))
		}
		return "", false
	})
	return out
}
