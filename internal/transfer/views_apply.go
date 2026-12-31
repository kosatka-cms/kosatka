package transfer

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
)

// saveView saves a View of several displays: its Default display.
func (w *writer) saveView(ctx context.Context, e entry) error {
	v := e.value.(*View)
	d, ok := w.here.views[v.Name]
	if !ok {
		seed := entity.ViewDisplayDef{MachineName: v.Name, BaseEntity: v.Base, DisplayType: w.typeOf(v.Name), CreatedBy: w.user}
		w.setSettings(&seed, v.Settings)
		created, err := w.site.views.CreateGroup(ctx, v.Label, seed)
		if err != nil {
			return err
		}
		d = *created
	} else {
		if v.Label != views.GroupLabel(d.Label) {
			d.Label = views.DefaultLabel(v.Label)
		}
		w.setSettings(&d, v.Settings)
		// Not through the service: it checks an address, and a Default
		// display has none.
		updated, err := w.site.viewRows.UpdateView(ctx, d)
		if err != nil {
			return err
		}
		d = *updated
	}
	w.here.views[v.Name] = d
	if err := w.setRows(ctx, d.ID, v.ViewConfig); err != nil {
		return err
	}
	// What visitors see is as it was published: those that follow the View
	// are published with it.
	for name, o := range w.here.displays {
		if o.ViewID != nil && *o.ViewID == *d.ViewID && o.PublishedAt != nil &&
			(!o.OverrideSettings || !o.OverrideFilters || !o.OverrideSort || !o.OverrideFields) {
			w.publish[name] = true
		}
	}
	return nil
}

// typeOf - the type of the first display of the file's View named view.
func (w *writer) typeOf(view string) entity.ViewDisplayType {
	for _, d := range w.file.ViewDisplays {
		if d.View == view {
			return d.Type
		}
	}
	return entity.ViewDisplayTypeBlock
}

// saveDisplay saves a display; it is published after everything else
// (publishDisplays).
func (w *writer) saveDisplay(ctx context.Context, e entry) error {
	v := e.value.(*ViewDisplay)
	d, ok := w.here.displays[v.Name]
	d.Label, d.BaseEntity, d.DisplayType, d.URLPath, d.Status = v.Label, v.Base, v.Type, v.Path, 0
	if v.Enabled {
		d.Status = 1
	}
	d.MetaTitle, d.MetaDescription, d.ThemeTemplate = v.MetaTitle, v.MetaDescription, v.Template
	d.AttachContentTypes, d.AttachTitle, d.AttachShowTitle, d.AttachWeight = strings.Join(v.ContentTypes, ","), v.Title, v.ShowTitle, v.Weight
	d.ProfileTabPath, d.ProfileTabAccess = v.TabPath, v.TabAccess
	var vocabularies []int
	for _, name := range v.Vocabularies {
		vocabularies = append(vocabularies, w.here.vocabularies[name].ID)
	}
	d.TermVocabularies = idText(vocabularies)
	own := func(what string) bool { return v.View != "" && !slices.Contains(v.Follows, what) }
	d.OverrideSettings, d.OverrideFilters, d.OverrideSort, d.OverrideFields = own(followSettings), own(followFilters), own(followSorts), own(followFields)
	if v.View != "" {
		d.ViewID = w.here.views[v.View].ViewID
	}
	settings := v.Settings
	if settings == nil {
		// Followed, its own aren't read: the View's, to start from when the
		// display stops following.
		d = d.WithSettingsOf(w.here.views[v.View])
	} else {
		w.setSettings(&d, settings)
	}
	if !ok {
		d.CreatedBy = w.user
		created, err := w.site.views.CreateView(ctx, d)
		if err != nil {
			return err
		}
		d.ID, d.MachineName = created.ID, v.Name
	}
	updated, err := w.site.views.UpdateView(ctx, d)
	if err != nil {
		return err
	}
	w.here.displays[v.Name] = *updated
	w.publish[v.Name] = true
	return w.setRows(ctx, updated.ID, v.ViewConfig)
}

// publishDisplays publishes the displays written, as they are now: visitors
// see a display as it was published last.
func (w *writer) publishDisplays(ctx context.Context) error {
	for _, name := range sortedKeys(w.publish) {
		if _, err := w.site.views.PublishDisplay(ctx, w.here.displays[name].ID); err != nil {
			return fmt.Errorf("publishing the view display %s: %w", name, err)
		}
	}
	return nil
}

// setSettings sets the display's settings to those of the file.
func (w *writer) setSettings(d *entity.ViewDisplayDef, s *ViewSettings) {
	d.DisplayStyle, d.GridColumns, d.PageSize, d.SkipItems = s.Style, s.Columns, s.PageSize, s.Skip
	d.EachDateFieldStorageID = w.storageID(s.EachDate)
	d.ShowPagination, d.PaginationAjax, d.ShowTotal = s.Pager, s.PagerAjax, s.Total
	d.ShowGlossary, d.GlossaryFieldStorageID = s.Glossary, w.storageID(s.GlossaryField)
	d.GroupByField, d.GroupDateFormat = s.GroupBy, s.GroupDates
	d.OverflowAfter, d.OverflowHeaderText = s.OverflowAfter, s.OverflowHeader
	c := s.Carousel
	d.CarouselSlidesPerView, d.CarouselEffect, d.CarouselAutoplay, d.CarouselLoop = c.Slides, c.Effect, c.Autoplay, c.Loop
	d.CarouselShowNavigation, d.CarouselShowPagination, d.CarouselLinkFieldStorageID = c.Navigation, c.Pagination, w.storageID(c.LinkField)
	d.HeaderText, d.FooterText, d.CustomCSS, d.RowTemplate = s.Header, s.Footer, s.CSS, s.RowTemplate
	d.CountContentTypes = strings.Join(s.CountTypes, ",")
	// A list the file brings is linked once written (linkTerms).
	d.TermLinkDisplayID = nil
	if t, ok := w.here.displays[s.LinkView]; ok && s.LinkView != "" {
		id := t.ID
		d.TermLinkDisplayID = &id
	}
}

// linkTerms links the rows of a View of terms (a View's or a display's
// own settings) to the list link_view names, once the displays are
// written: the file may bring the list.
func (w *writer) linkTerms(ctx context.Context, e entry) error {
	var s *ViewSettings
	switch v := e.value.(type) {
	case *View:
		s = v.Settings
	case *ViewDisplay:
		s = v.Settings
	}
	if s == nil || s.LinkView == "" {
		return nil
	}
	target := w.here.displays[s.LinkView].ID
	if e.kind == KindView {
		d := w.here.views[e.name]
		if d.TermLinkDisplayID != nil && *d.TermLinkDisplayID == target {
			return nil
		}
		d.TermLinkDisplayID = &target
		updated, err := w.site.viewRows.UpdateView(ctx, d)
		if err != nil {
			return err
		}
		w.here.views[e.name] = *updated
		return nil
	}
	d := w.here.displays[e.name]
	if d.TermLinkDisplayID != nil && *d.TermLinkDisplayID == target {
		return nil
	}
	d.TermLinkDisplayID = &target
	updated, err := w.site.views.UpdateView(ctx, d)
	if err != nil {
		return err
	}
	w.here.displays[e.name] = *updated
	return nil
}

// storageID - the ID of the field named name; nil - none.
func (w *writer) storageID(name string) *int {
	if name == "" {
		return nil
	}
	id := w.here.storages[name].ID
	return &id
}

// setRows replaces the filters, sorts and fields of the display with id.
func (w *writer) setRows(ctx context.Context, id int, c ViewConfig) error {
	var (
		filters entity.ViewFilterDefs
		sorts   entity.ViewSortDefs
		fields  entity.ViewFieldDefs
	)
	for _, f := range c.Filters {
		d := entity.ViewFilterDef{
			FieldStorageID: w.storageID(f.Field), ViaFieldStorageID: w.storageID(f.In), BuiltinField: entity.ViewFilterBuiltinField(f.Builtin),
			Operator: f.Operator, Value: f.Value, ValueIsRelative: f.Relative, Contextual: f.Contextual,
			Exposed: f.Exposed != "", ExposedParam: f.Exposed, ExposedLabel: f.ExposedLabel, FoundOnly: f.FoundOnly,
			OptionCounts: f.OptionCounts, OptionImageFieldStorageID: w.storageID(f.OptionImage), OptionImageStyle: f.OptionImageStyle,
			ShowRange: f.ShowRange, ShowSlider: f.ShowSlider,
		}
		var ids []int
		for _, t := range f.Terms {
			ids = append(ids, w.here.terms[t.name()].ID)
		}
		for _, name := range f.Users {
			id, err := w.site.userID(ctx, name)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		for _, name := range f.Vocabularies {
			ids = append(ids, w.here.vocabularies[name].ID)
		}
		if len(ids) > 0 {
			d.Value = idText(ids)
		}
		if f.Vocabulary != "" {
			d.Value = strconv.Itoa(w.here.vocabularies[f.Vocabulary].ID)
		}
		filters = append(filters, d)
	}
	for _, s := range c.Sorts {
		sorts = append(sorts, entity.ViewSortDef{
			FieldStorageID: w.storageID(s.Field), BuiltinField: entity.ViewSortBuiltin(s.Builtin), Direction: s.Direction,
			Params: s.Params, ExposedKey: s.Exposed, ExposedLabel: s.ExposedLabel,
		})
	}
	for _, f := range c.Fields {
		fields = append(fields, entity.ViewFieldDef{
			FieldStorageID: w.storageID(f.Field), BuiltinField: entity.ViewFieldBuiltinField(f.Builtin), Label: f.Label, ShowLabel: f.ShowLabel,
			ImageStyle: f.ImageStyle, ImageDisplay: f.Images, DateFormat: f.DateFormat, TagFormat: f.Tags, Formatter: f.Formatter, Layout: f.Layout,
			LinkTo: f.LinkTo, CSSClass: f.CSSClass, RewriteHTML: f.Rewrite, TrimLength: f.TrimLength,
			ExcludeFromDisplay: f.Excluded, HideInOverflow: f.HideInOverflow, FallbackFieldKey: f.Fallback, Params: f.Params,
		})
	}
	return w.site.views.SetRows(ctx, id, filters, sorts, fields)
}

func (w *writer) saveFrontPage(ctx context.Context, e entry) error {
	info, err := w.site.siteInfo.Get(ctx)
	if err != nil {
		return err
	}
	info.FrontFeedView = e.value.(*FrontPage).View
	return w.site.siteInfo.Update(ctx, info)
}
