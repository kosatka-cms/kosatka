package transfer

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// View - a View of several displays (entity.View): what they follow, its
// Default display. Name only tells a file's Views apart: a site gives its
// own.
type View struct {
	Name  string                `yaml:"name"`
	Label string                `yaml:"label"`
	Base  entity.ViewBaseEntity `yaml:"base"`

	ViewConfig `yaml:",inline"`
}

// ViewDisplay - a display (entity.ViewDisplayDef): alone, or one of the
// View's. Follows - which of settings, filters, sorts and fields it takes
// from its View, having none of its own.
type ViewDisplay struct {
	Name            string                 `yaml:"name"`
	Label           string                 `yaml:"label"`
	View            string                 `yaml:"view,omitempty"`
	Base            entity.ViewBaseEntity  `yaml:"base"`
	Type            entity.ViewDisplayType `yaml:"type"`
	Enabled         bool                   `yaml:"enabled,omitempty"`
	Path            string                 `yaml:"path,omitempty"`
	MetaTitle       string                 `yaml:"meta_title,omitempty"`
	MetaDescription string                 `yaml:"meta_description,omitempty"`
	// ContentTypes, Title, ShowTitle - an attachment's: the types it is
	// attached to; Vocabularies - a term display's (none - every one's);
	// TabPath, TabAccess - a profile tab's; Weight - of the three.
	ContentTypes []string                    `yaml:"content_types,omitempty"`
	Title        string                      `yaml:"title,omitempty"`
	ShowTitle    bool                        `yaml:"show_title,omitempty"`
	Vocabularies []string                    `yaml:"vocabularies,omitempty"`
	TabPath      string                      `yaml:"tab_path,omitempty"`
	TabAccess    entity.ViewProfileTabAccess `yaml:"tab_access,omitempty"`
	Weight       int                         `yaml:"weight,omitempty"`
	Template     string                      `yaml:"template,omitempty"`
	Follows      []string                    `yaml:"follows,omitempty"`
	// Unpublished - what the file has isn't what the visitors there see
	// yet: for the reader.
	Unpublished bool `yaml:"unpublished,omitempty"`

	ViewConfig `yaml:",inline"`
}

// What a display follows its View in (ViewDisplay.Follows).
const (
	followSettings = "settings"
	followFilters  = "filters"
	followSorts    = "sorts"
	followFields   = "fields"
)

// ViewConfig - what a display shows and how; Settings - nil when followed.
// Filters, sorts and fields - in their order.
type ViewConfig struct {
	Settings *ViewSettings `yaml:"settings,omitempty"`
	Filters  []ViewFilter  `yaml:"filters,omitempty"`
	Sorts    []ViewSort    `yaml:"sorts,omitempty"`
	Fields   []ViewField   `yaml:"fields,omitempty"`
}

// ViewSettings - a display's settings (entity.ViewSnapshotSettings).
type ViewSettings struct {
	Style          entity.ViewDisplayStyle `yaml:"style"`
	Columns        int                     `yaml:"columns"`
	PageSize       int                     `yaml:"page_size"`
	Skip           int                     `yaml:"skip,omitempty"`
	EachDate       string                  `yaml:"each_date,omitempty"`
	Pager          bool                    `yaml:"pager,omitempty"`
	PagerAjax      bool                    `yaml:"pager_ajax,omitempty"`
	Total          bool                    `yaml:"total,omitempty"`
	Glossary       bool                    `yaml:"glossary,omitempty"`
	GlossaryField  string                  `yaml:"glossary_field,omitempty"`
	GroupBy        string                  `yaml:"group_by,omitempty"`
	GroupDates     string                  `yaml:"group_dates,omitempty"`
	OverflowAfter  int                     `yaml:"overflow_after,omitempty"`
	OverflowHeader string                  `yaml:"overflow_header,omitempty"`
	Carousel       ViewCarousel            `yaml:"carousel,flow"`
	Header         string                  `yaml:"header,omitempty"`
	Footer         string                  `yaml:"footer,omitempty"`
	CSS            string                  `yaml:"css,omitempty"`
	RowTemplate    string                  `yaml:"row_template,omitempty"`
	// CountTypes - the content types a View of terms' number of items
	// counts (none - every type); LinkView - the page display whose list
	// its terms link to, filtered by them ("" - their pages).
	CountTypes []string `yaml:"count_types,omitempty,flow"`
	LinkView   string   `yaml:"link_view,omitempty"`
}

// ViewCarousel - the settings of the carousel style; LinkField - the field
// its slides link by.
type ViewCarousel struct {
	Slides     int    `yaml:"slides"`
	Effect     string `yaml:"effect"`
	Autoplay   bool   `yaml:"autoplay,omitempty"`
	Loop       bool   `yaml:"loop,omitempty"`
	Navigation bool   `yaml:"navigation,omitempty"`
	Pagination bool   `yaml:"pagination,omitempty"`
	LinkField  string `yaml:"link_field,omitempty"`
}

// ViewFilter - a filter (entity.ViewFilterDef) by a field, one of a blocks
// field's (In), or a builtin (a module's - "<module>.<name>"). Its value -
// Value, or what it names: Terms, Users, Vocabulary, Vocabularies (a View
// of terms' term_vocabulary). Exposed - the query
// parameter visitors filter by; FoundOnly - offering them only the values
// that find something, OptionCounts - with the number of items of each,
// OptionImage - an image field of the vocabulary's terms the options show
// (in the image style OptionImageStyle), ShowRange - a number's smallest
// and largest value found, ShowSlider - a "from-to" pair of them as a slider.
type ViewFilter struct {
	Field        string                    `yaml:"field,omitempty"`
	In           string                    `yaml:"in,omitempty"`
	Builtin      string                    `yaml:"builtin,omitempty"`
	Operator     entity.ViewFilterOperator `yaml:"operator"`
	Value        string                    `yaml:"value,omitempty"`
	Terms        []TermRef                 `yaml:"terms,omitempty"`
	Users        []string                  `yaml:"users,omitempty"`
	Vocabulary   string                    `yaml:"vocabulary,omitempty"`
	Vocabularies []string                  `yaml:"vocabularies,omitempty"`
	Relative     bool                      `yaml:"relative,omitempty"`
	Contextual   bool                      `yaml:"contextual,omitempty"`
	Exposed      string                    `yaml:"exposed,omitempty"`
	ExposedLabel string                    `yaml:"exposed_label,omitempty"`
	FoundOnly    bool                      `yaml:"found_only,omitempty"`
	OptionCounts bool                      `yaml:"option_counts,omitempty"`
	OptionImage  string                    `yaml:"option_image,omitempty"`
	// OptionImageStyle - by name.
	OptionImageStyle string `yaml:"option_image_style,omitempty"`
	ShowRange        bool   `yaml:"show_range,omitempty"`
	ShowSlider       bool   `yaml:"show_slider,omitempty"`
}

// ViewSort - a sort criterion (entity.ViewSortDef). Exposed - its value of
// the visitors' choice.
type ViewSort struct {
	Field        string            `yaml:"field,omitempty"`
	Builtin      string            `yaml:"builtin,omitempty"`
	Direction    string            `yaml:"direction"`
	Params       map[string]string `yaml:"params,omitempty"`
	Exposed      string            `yaml:"exposed,omitempty"`
	ExposedLabel string            `yaml:"exposed_label,omitempty"`
}

// ViewField - a field a display shows (entity.ViewFieldDef).
type ViewField struct {
	Field          string                     `yaml:"field,omitempty"`
	Builtin        string                     `yaml:"builtin,omitempty"`
	Label          string                     `yaml:"label,omitempty"`
	ShowLabel      bool                       `yaml:"show_label,omitempty"`
	ImageStyle     string                     `yaml:"image_style,omitempty"`
	Images         entity.ViewImageDisplay    `yaml:"images,omitempty"`
	DateFormat     string                     `yaml:"date_format,omitempty"`
	Tags           entity.ViewTagFormat       `yaml:"tags,omitempty"`
	Formatter      string                     `yaml:"formatter,omitempty"`
	Layout         entity.FieldLayout         `yaml:"layout,omitempty"`
	LinkTo         entity.ViewFieldLinkTarget `yaml:"link_to,omitempty"`
	CSSClass       string                     `yaml:"css_class,omitempty"`
	Rewrite        string                     `yaml:"rewrite,omitempty"`
	TrimLength     int                        `yaml:"trim_length,omitempty"`
	Excluded       bool                       `yaml:"excluded,omitempty"`
	HideInOverflow bool                       `yaml:"hide_in_overflow,omitempty"`
	Fallback       string                     `yaml:"fallback,omitempty"`
	Params         map[string]string          `yaml:"params,omitempty"`
}

// TermRef - a term by its vocabulary and slug.
type TermRef struct {
	Vocabulary string `yaml:"vocabulary"`
	Slug       string `yaml:"slug"`
}

// name - the term's name among the entries (termName).
func (r TermRef) name() string { return termName(r.Vocabulary, r.Slug) }

// target - what a row is by: a field, a field of a components field's components,
// a builtin.
func (f ViewFilter) target() string {
	if f.In != "" {
		return f.In + "/" + f.Field
	}
	return f.Field + f.Builtin
}
func (s ViewSort) target() string  { return s.Field + s.Builtin }
func (f ViewField) target() string { return f.Field + f.Builtin }

// hasValue - the operator compares with a value.
func hasValue(op entity.ViewFilterOperator) bool {
	return op != entity.ViewFilterOperatorEmpty && op != entity.ViewFilterOperatorNotEmpty && !op.IsDateState()
}

// vocabularyBuiltin, userBuiltin, typeBuiltin - what a builtin filter's
// value names: a vocabulary, accounts, content types.
func vocabularyBuiltin(b string) bool {
	return b == string(entity.ViewFilterBuiltinSharesTermsWithCurrentNode) || b == string(entity.ViewFilterBuiltinSimilarToCurrentNode)
}
func userBuiltin(b string) bool {
	return b == string(entity.ViewFilterBuiltinCreatedBy) || b == string(entity.ViewFilterBuiltinCommentCreatedBy)
}
func typeBuiltin(b string) bool {
	return b == string(entity.ViewFilterBuiltinContentType) || b == string(entity.ViewFilterBuiltinCommentNodeType)
}

// vocabulariesBuiltin - a builtin filter whose value names vocabularies.
func vocabulariesBuiltin(b string) bool {
	return b == string(entity.ViewFilterBuiltinTermVocabulary)
}

// trimmedList - the parts of a comma-separated list, none empty.
func trimmedList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// idList - the IDs of a comma-separated list.
func idList(s string) []int {
	var out []int
	for _, p := range trimmedList(s) {
		if id, err := strconv.Atoi(p); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// idText - IDs as a filter's value keeps them.
func idText(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

// readViews reads the Views: those of several displays (their Default),
// and every display.
func (s *Site) readViews(ctx context.Context, h *snapshot) error {
	h.indexReferences()
	list, err := s.views.Views(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if !d.IsDefault {
			if err := s.readDisplay(ctx, h, d, ""); err != nil {
				return err
			}
			continue
		}
		group, err := s.views.ViewContainerByID(ctx, d.ViewIDValue())
		if err != nil {
			return err
		}
		v := View{Name: group.MachineName, Label: views.GroupLabel(d.Label), Base: baseOf(d)}
		if v.ViewConfig, err = s.readViewConfig(ctx, h, d, v.Name); err != nil {
			return err
		}
		h.views[v.Name] = d
		h.file.Views = append(h.file.Views, v)
		displays, err := s.views.DisplaysOfView(ctx, d.ViewIDValue())
		if err != nil {
			return err
		}
		for _, d := range displays {
			if err := s.readDisplay(ctx, h, d, v.Name); err != nil {
				return err
			}
		}
	}
	slices.SortFunc(h.file.Views, func(a, b View) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(h.file.ViewDisplays, func(a, b ViewDisplay) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// baseOf - what the display lists; the column may be empty.
func baseOf(d entity.ViewDisplayDef) entity.ViewBaseEntity {
	switch {
	case d.IsComment():
		return entity.ViewBaseEntityComment
	case d.IsTerm():
		return entity.ViewBaseEntityTerm
	}
	return entity.ViewBaseEntityContent
}

// readDisplay reads a display, of the View named view ("" - alone).
func (s *Site) readDisplay(ctx context.Context, h *snapshot, d entity.ViewDisplayDef, view string) error {
	config, err := s.readViewConfig(ctx, h, d, d.MachineName)
	if err != nil {
		return err
	}
	unpublished, err := s.views.HasUnpublishedChanges(ctx, d.ID)
	if err != nil {
		return err
	}
	v := ViewDisplay{
		Name: d.MachineName, Label: d.Label, View: view, Base: baseOf(d), Type: d.DisplayType, Enabled: d.Status == 1,
		Path: d.URLPath, MetaTitle: d.MetaTitle, MetaDescription: d.MetaDescription, Template: d.ThemeTemplate,
		Unpublished: unpublished, ViewConfig: config,
	}
	switch d.DisplayType {
	case entity.ViewDisplayTypeAttachment:
		v.ContentTypes, v.Title, v.ShowTitle, v.Weight = d.AttachContentTypeList(), d.AttachTitle, d.AttachShowTitle, d.AttachWeight
	case entity.ViewDisplayTypeTerm:
		v.Weight = d.AttachWeight
		for _, id := range d.TermVocabularyIDs() {
			if name, ok := h.vocabularyName(id); ok {
				v.Vocabularies = append(v.Vocabularies, name)
			} else {
				h.leaveOut(SectionViews, d.MachineName, i18n.N("vocabularies: one deleted since"))
			}
		}
	case entity.ViewDisplayTypeUserTab:
		v.TabPath, v.TabAccess, v.Weight = d.ProfileTabPath, d.ProfileTabAccess, d.AttachWeight
	}
	for _, f := range []struct {
		name string
		own  bool
	}{{followSettings, d.CanEditSettings()}, {followFilters, d.CanEditFilters()}, {followSorts, d.CanEditSort()}, {followFields, d.CanEditFields()}} {
		if !f.own {
			v.Follows = append(v.Follows, f.name)
		}
	}
	h.displays[d.MachineName] = d
	h.file.ViewDisplays = append(h.file.ViewDisplays, v)
	return nil
}

// readViewConfig - the display's own settings, filters, sorts and fields;
// name - the thing's, for what is left out.
func (s *Site) readViewConfig(ctx context.Context, h *snapshot, d entity.ViewDisplayDef, name string) (ViewConfig, error) {
	var c ViewConfig
	left := func(setting string) { h.leaveOut(SectionViews, name, setting) }
	if d.CanEditSettings() {
		c.Settings = &ViewSettings{
			Style: d.DisplayStyle, Columns: d.GridColumns, PageSize: d.PageSize, Skip: d.SkipItems,
			EachDate: h.storageName(d.EachDateFieldStorageIDValue()),
			Pager:    d.ShowPagination, PagerAjax: d.PaginationAjax, Total: d.ShowTotal,
			Glossary: d.ShowGlossary, GlossaryField: h.storageName(d.GlossaryFieldStorageIDValue()),
			GroupBy: d.GroupByField, GroupDates: d.GroupDateFormat,
			OverflowAfter: d.OverflowAfter, OverflowHeader: d.OverflowHeaderText,
			Carousel: ViewCarousel{
				Slides: d.CarouselSlidesPerView, Effect: d.CarouselEffect, Autoplay: d.CarouselAutoplay, Loop: d.CarouselLoop,
				Navigation: d.CarouselShowNavigation, Pagination: d.CarouselShowPagination, LinkField: h.storageName(d.CarouselLinkFieldStorageIDValue()),
			},
			Header: d.HeaderText, Footer: d.FooterText, CSS: d.CustomCSS, RowTemplate: d.RowTemplate,
			CountTypes: d.CountContentTypeList(),
		}
		if d.TermLinkDisplayID != nil {
			target, err := s.views.ViewByID(ctx, *d.TermLinkDisplayID)
			switch {
			case entity.IsNotFound(err):
				left(i18n.N("link_view: the list deleted since"))
			case err != nil:
				return c, err
			default:
				c.Settings.LinkView = target.MachineName
			}
		}
		for _, text := range []string{d.HeaderText, d.FooterText, d.CustomCSS, d.RowTemplate} {
			h.leaveFiles(SectionViews, name, text)
		}
	}
	if d.CanEditFilters() {
		rows, err := s.views.FiltersByViewID(ctx, d.ID)
		if err != nil {
			return c, err
		}
		for _, r := range rows.SortBySortOrder() {
			f, err := s.viewFilter(ctx, h, r)
			if err != nil {
				return c, err
			}
			if f.target() == "" {
				left(i18n.N("a filter by a field deleted since"))
				continue
			}
			if f.lost {
				h.leaveOut(SectionViews, name, i18n.N("what a filter names, deleted since"), f.target())
			}
			c.Filters = append(c.Filters, f.ViewFilter)
		}
	}
	if d.CanEditSort() {
		rows, err := s.views.SortsByViewID(ctx, d.ID)
		if err != nil {
			return c, err
		}
		for _, r := range rows.SortBySortOrder() {
			v := ViewSort{
				Field: h.storageName(r.FieldStorageIDValue()), Builtin: builtinOf(r.FieldStorageID, string(r.BuiltinField)),
				Direction: r.Direction, Params: r.Params, Exposed: r.ExposedKey, ExposedLabel: r.ExposedLabel,
			}
			if v.target() == "" {
				left(i18n.N("a sort by a field deleted since"))
				continue
			}
			c.Sorts = append(c.Sorts, v)
		}
	}
	if d.CanEditFields() {
		rows, err := s.views.FieldsByViewID(ctx, d.ID)
		if err != nil {
			return c, err
		}
		for _, r := range rows.SortBySortOrder() {
			v := ViewField{
				Field: h.storageName(r.FieldStorageIDValue()), Builtin: builtinOf(r.FieldStorageID, string(r.BuiltinField)),
				Label: r.Label, ShowLabel: r.ShowLabel, ImageStyle: r.ImageStyle, Images: r.ImageDisplay, DateFormat: r.DateFormat,
				Tags: r.TagFormat, Formatter: r.Formatter, Layout: r.Layout, LinkTo: r.LinkTo, CSSClass: r.CSSClass, Rewrite: r.RewriteHTML,
				TrimLength: r.TrimLength, Excluded: r.ExcludeFromDisplay, HideInOverflow: r.HideInOverflow, Fallback: r.FallbackFieldKey, Params: r.Params,
			}
			if v.target() == "" {
				left(i18n.N("a field deleted since"))
				continue
			}
			c.Fields = append(c.Fields, v)
			h.leaveFiles(SectionViews, name, r.RewriteHTML)
		}
	}
	return c, nil
}

// builtinOf - the builtin of a row without a field.
func builtinOf(storageID *int, builtin string) string {
	if storageID != nil {
		return ""
	}
	return builtin
}

// readFilter - a filter as the file has it; lost - what some of its value
// named is gone.
type readFilter struct {
	ViewFilter
	lost bool
}

// viewFilter - the filter r, its value's IDs by name. A value nothing reads
// (an exposed filter's, an operator's without one) stays out.
func (s *Site) viewFilter(ctx context.Context, h *snapshot, r entity.ViewFilterDef) (readFilter, error) {
	f := readFilter{ViewFilter: ViewFilter{
		Field: h.storageName(r.FieldStorageIDValue()), In: h.storageName(r.ViaFieldStorageIDValue()),
		Builtin: builtinOf(r.FieldStorageID, string(r.BuiltinField)), Operator: r.Operator, Contextual: r.Contextual,
	}}
	if r.Exposed {
		f.Exposed, f.ExposedLabel, f.FoundOnly = r.ExposedParam, r.ExposedLabel, r.FoundOnly
		f.OptionCounts, f.ShowRange, f.ShowSlider = r.OptionCounts, r.ShowRange, r.ShowSlider
		f.OptionImage, f.OptionImageStyle = h.storageName(r.OptionImageFieldStorageIDValue()), r.OptionImageStyle
	}
	switch {
	case vocabularyBuiltin(f.Builtin):
		if id, err := strconv.Atoi(strings.TrimSpace(r.Value)); err == nil && id > 0 {
			name, ok := h.vocabularyName(id)
			f.Vocabulary, f.lost = name, !ok
		}
	case r.Exposed, r.Contextual, !hasValue(r.Operator):
	case vocabulariesBuiltin(f.Builtin):
		for _, id := range idList(r.Value) {
			if name, ok := h.vocabularyName(id); ok {
				f.Vocabularies = append(f.Vocabularies, name)
			} else {
				f.lost = true
			}
		}
	case userBuiltin(f.Builtin):
		ids := idList(r.Value)
		users, err := s.users.ByIDs(ctx, ids)
		if err != nil {
			return f, err
		}
		for _, id := range ids {
			if u, ok := users[id]; ok {
				f.Users = append(f.Users, u.Username)
			} else {
				f.lost = true
			}
		}
	case f.Field != "" && h.storages[f.Field].FieldType == entity.FieldTypeTaxonomy:
		for _, id := range idList(r.Value) {
			if t, ok := h.termRefs[id]; ok {
				f.Terms = append(f.Terms, t)
			} else {
				f.lost = true
			}
		}
	default:
		f.Value, f.Relative = strings.TrimSpace(r.Value), r.ValueIsRelative
	}
	return f, nil
}

// indexReferences fills what turns the IDs of fields and terms into names.
func (h *snapshot) indexReferences() {
	h.storageNames = make(map[int]string, len(h.storages))
	for name, f := range h.storages {
		h.storageNames[f.ID] = name
	}
	h.termRefs = make(map[int]TermRef, len(h.terms))
	for _, v := range h.file.Vocabularies {
		for _, t := range v.Terms {
			ref := TermRef{Vocabulary: v.Name, Slug: t.Slug}
			h.termRefs[h.terms[ref.name()].ID] = ref
		}
	}
}

// storageName - the name of the field with the storage id ("" - none).
func (h *snapshot) storageName(id int) string { return h.storageNames[id] }

// vocabularyName - the name of the vocabulary with id.
func (h *snapshot) vocabularyName(id int) (string, bool) {
	return nameByID(h.vocabularies, id, func(x entity.TaxonomyVocabulary) int { return x.ID })
}
