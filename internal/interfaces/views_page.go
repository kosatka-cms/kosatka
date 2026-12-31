package interfaces

import (
	"bytes"
	"context"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/pagination"
)

// viewGlossaryItem - a glossary bar entry plus its URL, keeping
// entity.GlossaryItem presentation-free.
type viewGlossaryItem struct {
	entity.GlossaryItem
	URL string
}

// exposedFilterKind - which HTML control an exposedFilterFormField
// renders as (dynamic/list.html's view_exposed_filters block).
type exposedFilterKind string

const (
	exposedFilterKindText   exposedFilterKind = "text"   // <input>, type set by InputType
	exposedFilterKindSelect exposedFilterKind = "select" // <select>, single-value
	// exposedFilterKindCheckboxes - a checkbox per option, several may be
	// ticked: an in/not_in filter (the values come comma-joined,
	// QueryFilterValues).
	exposedFilterKindCheckboxes exposedFilterKind = "checkboxes"
	// exposedFilterKindSort - the visitors' choice of the exposed sort
	// criteria: a select with no "All" (one of them always applies).
	exposedFilterKindSort exposedFilterKind = "sort"
	// exposedFilterKindBlank - the checkbox beside a slider that keeps the
	// items without a value of the field.
	exposedFilterKindBlank exposedFilterKind = "blank"
)

// exposedFilterFormField - the public form control for one exposed
// ViewFilterDef, resolved by buildExposedFilterFields (label fallback,
// taxonomy options).
type exposedFilterFormField struct {
	Label     string
	Param     string
	Kind      exposedFilterKind
	InputType string // "search" | "number" | "date" - only meaningful when Kind==exposedFilterKindText
	Value     string // current value from the request, for round-tripping into the control
	Options   []exposedFilterOption
	// Checked - the ticked options of a checkboxes field (Value split).
	Checked map[string]bool
	// FoundOnly - Options are only those that find something
	// (entity.ViewFilterDef.FoundOnly) and the chosen ones.
	FoundOnly bool
	// Counts - each of Options has its Count (entity.ViewFilterDef.
	// OptionCounts).
	Counts bool
	// Range - of a number field showing its range (entity.ViewFilterDef.
	// ShowRange): the smallest and the largest value among the items the
	// filters on other fields find; nil - none of them has one.
	Range *exposedFilterRange
	// Slider - the field is an end of a slider (entity.ViewFilterDef.
	// ShowSlider); nil - a plain field.
	Slider *exposedFilterSlider
	// Follows - Options, their counts and Range follow the other filters
	// as the visitor chooses them (entity.ViewFilterDef.Faceted): the
	// script app/90-views.js asks for the form anew.
	Follows bool
}

// exposedFilterSlider - what the script needs to put a two-handle slider
// over a "from" and a "to" number field: the scale (the range found),
// the step, which end the field is, and the parameter of the checkbox
// that keeps the items without a value (the pair's group).
type exposedFilterSlider struct {
	Min, Max float64
	Step     string
	End      string // "from" (>=) | "to" (<=)
	Group    string
}

// exposedFilterRange - exposedFilterFormField.Range.
type exposedFilterRange struct {
	Min, Max float64
}

// choiceFilterField - an exposed filter on options: a select for eq (one
// of them), checkboxes for in and not_in (several), the current value
// (comma-separated for several) marked.
func choiceFilterField(label, param string, op entity.ViewFilterOperator, value string, options []exposedFilterOption) exposedFilterFormField {
	field := exposedFilterFormField{Label: label, Param: param, Kind: exposedFilterKindSelect, Value: value, Options: options}
	if op == entity.ViewFilterOperatorIn || op == entity.ViewFilterOperatorNotIn {
		field.Kind, field.Checked = exposedFilterKindCheckboxes, map[string]bool{}
		for _, v := range strings.Split(value, ",") {
			if v = strings.TrimSpace(v); v != "" {
				field.Checked[v] = true
			}
		}
	}
	return field
}

type exposedFilterOption struct {
	Value string
	Label string
	// NotFound - of a FoundOnly field: chosen, though it finds nothing with
	// the other filters.
	NotFound bool
	// Count - of a field with Counts: the items the option finds with the
	// other filters as they are chosen; Empty - none (an option of a field
	// that isn't FoundOnly, kept, shown as empty).
	Count int
	Empty bool
	// Image - the option's picture: a term's, in the field
	// entity.ViewFilterDef.OptionImageFieldStorageID; empty Src - none.
	Image imageurl.Picture
}

// viewFiltersParam - the query parameter asking a View page for its
// filters' form alone, as JSON (renderViewFilters): no exposed parameter
// begins with "_" (views.ValidExposedParam), and the address isn't the
// page's, so no cache takes one for the other.
const viewFiltersParam = "_filters"

// limitToFound leaves a choice field the options that find something
// (counts: the items each value finds) and the chosen ones, marked when
// they don't. terms - the vocabulary of a field by terms: a term whose
// parent is left out is labelled as one of the top.
func limitToFound(field *exposedFilterFormField, counts map[string]int, terms entity.TaxonomyTerms) {
	kept := make([]exposedFilterOption, 0, len(counts))
	for _, o := range field.Options {
		found := counts[o.Value] > 0
		if !found && o.Value != field.Value && !field.Checked[o.Value] {
			continue
		}
		o.NotFound = !found
		kept = append(kept, o)
	}
	field.Options, field.FoundOnly, field.Follows = kept, true, true
	if len(terms) == 0 {
		return
	}
	var left entity.TaxonomyTerms
	for _, t := range terms {
		if id := strconv.Itoa(t.ID); slices.ContainsFunc(kept, func(o exposedFilterOption) bool { return o.Value == id }) {
			left = append(left, t)
		}
	}
	labels := left.BuildHierarchy()
	for i, o := range kept {
		if id, err := strconv.Atoi(o.Value); err == nil && labels[id] != "" {
			kept[i].Label = labels[id]
		}
	}
}

// countOptions gives each option of a choice field the items it finds
// (counts), marking those finding none.
func countOptions(field *exposedFilterFormField, counts map[string]int) {
	field.Counts, field.Follows = true, true
	for i, o := range field.Options {
		field.Options[i].Count = counts[o.Value]
		field.Options[i].Empty = counts[o.Value] == 0
	}
}

// exposedSortField - the visitors' choice of the display's exposed sort
// criteria (sorts in order), the applied one (entity.ViewSortDefs.
// WithChoice: chosen, else the first) selected; false - none offered.
func exposedSortField(ctx context.Context, sorts entity.ViewSortDefs, chosen string) (exposedFilterFormField, bool) {
	exposed := sorts.Exposed()
	if len(exposed) == 0 {
		return exposedFilterFormField{}, false
	}
	field := exposedFilterFormField{Label: i18n.T(ctx, "Sort by"), Param: entity.ViewSortParam, Kind: exposedFilterKindSort, Value: exposed[0].ExposedKey}
	for _, s := range exposed {
		field.Options = append(field.Options, exposedFilterOption{Value: s.ExposedKey, Label: s.ExposedLabel})
		if s.ExposedKey == chosen {
			field.Value = chosen
		}
	}
	return field, true
}

// buildExposedFilterFields resolves each exposed filter (sorted by the caller)
// into its public form control. fieldStorages, fieldStorageLabels and
// taxonomyOptions are pre-resolved by the caller.
//
// A choice filter (taxonomy, a list's options, a module's choices) is a
// select for eq and checkboxes for in/not_in (their repeated parameter
// comes comma-joined, QueryFilterValues). Filters without a meaningful
// public control are omitted:
//   - empty/not_empty operators (no value to enter);
//   - field types without a control (image, reference, group) and
//     builtins other than "title" (the rest are staff-only filters).
func buildExposedFilterFields(
	ctx context.Context,
	filters entity.ViewFilterDefs,
	fieldStorages map[int]entity.FieldStorageDef,
	fieldStorageLabels map[int]string,
	taxonomyOptions map[int][]exposedFilterOption,
	queryParams map[string]string,
) []exposedFilterFormField {
	var out []exposedFilterFormField
	for _, f := range filters {
		if !f.Exposed || f.ExposedParam == "" {
			continue
		}
		label := func(fallback string) string {
			if f.ExposedLabel != "" {
				return f.ExposedLabel
			}
			return fallback
		}
		switch {
		case f.FieldStorageID != nil:
			fs, ok := fieldStorages[*f.FieldStorageID]
			if !ok {
				continue
			}
			fallbackLabel := fieldStorageLabels[fs.ID]
			if fallbackLabel == "" {
				fallbackLabel = fs.MachineName
			}
			switch fs.FieldType {
			case entity.FieldTypeText, entity.FieldTypeEmail, entity.FieldTypePhone:
				if f.Operator != entity.ViewFilterOperatorContains && f.Operator != entity.ViewFilterOperatorEq {
					continue
				}
				out = append(out, exposedFilterFormField{
					Label: label(fallbackLabel), Param: f.ExposedParam,
					Kind: exposedFilterKindText, InputType: "search",
					Value: queryParams[f.ExposedParam],
				})
			case entity.FieldTypeNumber:
				if f.Operator != entity.ViewFilterOperatorEq && f.Operator != entity.ViewFilterOperatorGte && f.Operator != entity.ViewFilterOperatorLte {
					continue
				}
				out = append(out, exposedFilterFormField{
					Label: label(fallbackLabel), Param: f.ExposedParam,
					Kind: exposedFilterKindText, InputType: "number",
					Value: queryParams[f.ExposedParam],
				})
			case entity.FieldTypeDate:
				if f.Operator != entity.ViewFilterOperatorEq && f.Operator != entity.ViewFilterOperatorGte && f.Operator != entity.ViewFilterOperatorLte {
					continue
				}
				out = append(out, exposedFilterFormField{
					Label: label(fallbackLabel), Param: f.ExposedParam,
					Kind: exposedFilterKindText, InputType: "date",
					Value: queryParams[f.ExposedParam],
				})
			case entity.FieldTypeBool:
				if f.Operator != entity.ViewFilterOperatorEq {
					continue
				}
				out = append(out, exposedFilterFormField{
					Label: label(fallbackLabel), Param: f.ExposedParam,
					Kind: exposedFilterKindSelect, Value: queryParams[f.ExposedParam],
					Options: []exposedFilterOption{{Value: "true", Label: i18n.T(ctx, "Yes")}, {Value: "false", Label: i18n.T(ctx, "No")}},
				})
			case entity.FieldTypeTaxonomy:
				// One term (eq), or several (in, not_in).
				if !isChoiceOperator(f.Operator) {
					continue
				}
				out = append(out, choiceFilterField(label(fallbackLabel), f.ExposedParam, f.Operator, queryParams[f.ExposedParam], taxonomyOptions[fs.ID]))
			case entity.FieldTypeList:
				// One of the list's options (eq), or several (in, not_in).
				if !isChoiceOperator(f.Operator) {
					continue
				}
				var options []exposedFilterOption
				for _, o := range (entity.FieldInstanceDef{Config: fs.Config}).AllowedValues() {
					options = append(options, exposedFilterOption{Value: o.Value, Label: o.Label})
				}
				out = append(out, choiceFilterField(label(fallbackLabel), f.ExposedParam, f.Operator, queryParams[f.ExposedParam], options))
			default:
				continue
			}
		case moduleChoiceFilter(f) != nil:
			// A module's choice filter: one of its options.
			if f.Operator != entity.ViewFilterOperatorEq && f.Operator != entity.ViewFilterOperatorIn {
				continue
			}
			mf := moduleChoiceFilter(f)
			opts, err := mf.Options(ctx)
			if err != nil {
				continue
			}
			var options []exposedFilterOption
			for _, o := range opts {
				options = append(options, exposedFilterOption{Value: o.Value, Label: o.Label})
			}
			out = append(out, choiceFilterField(label(i18n.T(ctx, mf.Label)), f.ExposedParam, f.Operator, queryParams[f.ExposedParam], options))
		case f.BuiltinField == entity.ViewFilterBuiltinTitle:
			if f.Operator != entity.ViewFilterOperatorContains && f.Operator != entity.ViewFilterOperatorEq {
				continue
			}
			out = append(out, exposedFilterFormField{
				Label: label(i18n.T(ctx, "Title")), Param: f.ExposedParam,
				Kind: exposedFilterKindText, InputType: "search",
				Value: queryParams[f.ExposedParam],
			})
		default:
			continue
		}
	}
	return out
}

// moduleChoiceFilter - f's module choice filter (views.ModuleFilter with
// Options), nil - f isn't one.
func moduleChoiceFilter(f entity.ViewFilterDef) *entity.ViewModuleFilter {
	if f.FieldStorageID != nil {
		return nil
	}
	mf, ok := views.ModuleFilter(string(f.BuiltinField))
	if !ok || !mf.Choice() {
		return nil
	}
	return &mf
}

// buildViewExposedFilterFields loads the field storages and taxonomy options
// the exposed filters of cfg need and builds their public form controls:
// the options of a filter offering only what is found limited to it
// (limitToFound), counted (countOptions) and with the terms' pictures
// (addOptionImages), a number's range.
// Shared by ViewPageFallback (query string) and ViewPreview (posted draft
// values): the values are rc's.
func (c *DynamicContentController) buildViewExposedFilterFields(ctx context.Context, cfg views.Config, rc views.RunContext) []exposedFilterFormField {
	viewID, filters := cfg.View.ID, cfg.Filters
	exposedFieldStorages := make(map[int]entity.FieldStorageDef)
	for _, f := range filters {
		if !f.Exposed || f.FieldStorageID == nil {
			continue
		}
		fs, err := c.contentTypeService.FieldStorageByID(ctx, *f.FieldStorageID)
		if err != nil {
			c.LogFailure(err, "error loading exposed filter's field storage", "viewID", viewID, "fieldStorageID", *f.FieldStorageID)
			continue
		}
		exposedFieldStorages[*f.FieldStorageID] = *fs
	}
	exposedFieldStorageLabels, err := c.contentTypeService.FieldInstanceLabelsByFieldStorageIDs(ctx, slices.Collect(maps.Keys(exposedFieldStorages)))
	if err != nil {
		c.LogFailure(err, "error loading exposed filter field labels", "viewID", viewID)
	}
	taxonomyOptions := make(map[int][]exposedFilterOption)
	taxonomyTerms := make(map[int]entity.TaxonomyTerms)
	for _, fs := range exposedFieldStorages {
		if fs.FieldType != entity.FieldTypeTaxonomy {
			continue
		}
		terms, err := c.taxonomyService.TermsByVocabularyID(ctx, fs.VocabularyID())
		if err != nil {
			c.LogFailure(err, "error loading exposed filter's taxonomy terms", "viewID", viewID, "fieldStorageID", fs.ID)
			continue
		}
		// Indented labels (BuildHierarchy) so child terms read as nested in
		// the <select>.
		hierarchyLabels := terms.BuildHierarchy()
		opts := make([]exposedFilterOption, 0, len(terms))
		for _, t := range terms.SortByHierarchy() {
			opts = append(opts, exposedFilterOption{Value: strconv.Itoa(t.ID), Label: hierarchyLabels[t.ID]})
		}
		taxonomyOptions[fs.ID], taxonomyTerms[fs.ID] = opts, terms
	}
	fields := buildExposedFilterFields(ctx, filters.SortBySortOrder(), exposedFieldStorages, exposedFieldStorageLabels, taxonomyOptions, rc.QueryParams)
	defs := make(map[string]entity.ViewFilterDef, len(filters))
	for _, f := range filters {
		if f.Exposed {
			defs[f.ExposedParam] = f
		}
	}
	for i, field := range fields {
		f := defs[field.Param]
		fields[i].Follows = f.Faceted()
		if f.OptionImageFieldStorageID != nil {
			c.addOptionImages(ctx, &fields[i], f, taxonomyTerms[f.FieldStorageIDValue()])
		}
	}
	facets, err := c.viewService.FilterFacets(ctx, cfg, rc)
	if err != nil {
		// Every option stays, uncounted.
		c.LogFailure(err, "error finding the facets of the exposed filters", "viewID", viewID)
		return fields
	}
	for i, field := range fields {
		facet, ok := facets[field.Param]
		if !ok {
			continue
		}
		f := defs[field.Param]
		if f.FoundOnly {
			limitToFound(&fields[i], facet.Counts, taxonomyTerms[f.FieldStorageIDValue()])
		}
		if f.OptionCounts {
			countOptions(&fields[i], facet.Counts)
		}
		if f.ShowRange && facet.HasRange {
			fields[i].Range = &exposedFilterRange{Min: facet.Min, Max: facet.Max}
		}
	}
	return addSliders(ctx, fields, filters, defs, facets, exposedFieldStorages, rc.QueryParams)
}

// addSliders marks the number fields that are the two ends of a slider
// (entity.ViewFilterDef.ShowSlider: a "from" and a "to" filter of one
// field, both with it, over a range found with more than one value) and
// puts after the later of them the checkbox that keeps the items without
// a value. Any other field stays as it is.
func addSliders(ctx context.Context, fields []exposedFilterFormField, filters entity.ViewFilterDefs, defs map[string]entity.ViewFilterDef, facets map[string]entity.ViewFilterFacet, storages map[int]entity.FieldStorageDef, queryParams map[string]string) []exposedFilterFormField {
	type pair struct{ from, to, last int }
	pairs := map[string]*pair{}
	for i, field := range fields {
		f, ok := defs[field.Param]
		facet := facets[field.Param]
		if !ok || !f.ShowSlider || field.Kind != exposedFilterKindText || field.InputType != "number" || !facet.HasRange || facet.Min >= facet.Max {
			continue
		}
		group := filters.BlankParam(f)
		p := pairs[group]
		if p == nil {
			p = &pair{from: -1, to: -1}
			pairs[group] = p
		}
		switch f.Operator {
		case entity.ViewFilterOperatorGte:
			p.from = i
		case entity.ViewFilterOperatorLte:
			p.to = i
		}
		p.last = max(p.last, i)
	}
	var blanks []int
	for group, p := range pairs {
		if p.from < 0 || p.to < 0 {
			continue
		}
		f := defs[fields[p.from].Param]
		facet := facets[fields[p.from].Param]
		step := sliderStep(storages[f.FieldStorageIDValue()], facet.Min, facet.Max)
		fields[p.from].Slider = &exposedFilterSlider{Min: facet.Min, Max: facet.Max, Step: step, End: "from", Group: group}
		fields[p.to].Slider = &exposedFilterSlider{Min: facet.Min, Max: facet.Max, Step: step, End: "to", Group: group}
		blanks = append(blanks, p.last)
	}
	// From the end, so the places of the others stay.
	slices.SortFunc(blanks, func(a, b int) int { return b - a })
	for _, at := range blanks {
		group := fields[at].Slider.Group
		blank := exposedFilterFormField{Label: i18n.T(ctx, "Show items without a value"), Param: group, Kind: exposedFilterKindBlank, Value: queryParams[group]}
		fields = slices.Insert(fields, at+1, blank)
	}
	return fields
}

// sliderStep - the step of a slider over the number field fs: one unit of
// its last decimal (1 for whole numbers); a field of any number - by the
// decimals of the ends of its range.
func sliderStep(fs entity.FieldStorageDef, low, high float64) string {
	if step := (entity.FieldInstanceDef{Config: fs.Config}).NumberStep(); step != "any" {
		return step
	}
	decimals := 0
	for _, v := range []float64{low, high} {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if i := strings.IndexByte(s, '.'); i >= 0 {
			decimals = max(decimals, len(s)-i-1)
		}
	}
	return strconv.FormatFloat(math.Pow10(-decimals), 'f', -1, 64)
}

// addOptionImages gives the options of field, a choice of terms, the
// terms' pictures in f's image field and style; a term without one has
// none.
func (c *DynamicContentController) addOptionImages(ctx context.Context, field *exposedFilterFormField, f entity.ViewFilterDef, terms entity.TaxonomyTerms) {
	if len(terms) == 0 || c.termFields == nil {
		return
	}
	image, err := c.contentTypeService.FieldStorageByID(ctx, *f.OptionImageFieldStorageID)
	if err != nil {
		c.LogFailure(err, "error loading the field of an exposed filter's pictures", "fieldStorageID", *f.OptionImageFieldStorageID)
		return
	}
	withFields := slices.Clone(terms)
	if err := c.termFields.Attach(ctx, withFields); err != nil {
		c.LogFailure(err, "error loading the pictures of an exposed filter's terms", "fieldStorageID", image.ID)
		return
	}
	pictures := make(map[string]imageurl.Picture, len(withFields))
	for _, t := range withFields {
		file := t.Image(image.MachineName)
		if file.URI == "" {
			continue
		}
		if f.OptionImageStyle == "" {
			pictures[strconv.Itoa(t.ID)] = imageurl.OriginalPicture(file)
		} else {
			pictures[strconv.Itoa(t.ID)] = imageurl.StyledPicture(file, f.OptionImageStyle)
		}
	}
	for i, o := range field.Options {
		field.Options[i].Image = pictures[o.Value]
	}
}

// viewFilterForm - the filters' form of a View page: its exposed filters,
// then the visitors' choice of sort.
func (c *DynamicContentController) viewFilterForm(ctx context.Context, cfg views.Config, rc views.RunContext) []exposedFilterFormField {
	fields := c.buildViewExposedFilterFields(ctx, cfg, rc)
	if sort, ok := exposedSortField(ctx, cfg.Sorts.SortBySortOrder(), rc.QueryParams[entity.ViewSortParam]); ok {
		fields = append(fields, sort)
	}
	return fields
}

// renderViewFilters answers a View page asked for its filters' form alone
// (viewFiltersParam) with {"html": the form, "total": the number of items
// its values find}, its values those of the query: a choice offering only
// what is found follows the others while the visitor fills the form in,
// and a theme may show the number before the list is asked for (the form
// has it as .total, as on the page). The list is only counted: no total
// when that fails.
func (c *DynamicContentController) renderViewFilters(w http.ResponseWriter, r *http.Request, cfg views.Config, rc views.RunContext, path string) {
	ctx := r.Context()
	data := withRequestContext(ctx, map[string]any{"exposedFilters": c.viewFilterForm(ctx, cfg, rc), "viewURLPath": path})
	answer := map[string]any{}
	// A page of one item: only its total is wanted.
	count := cfg
	count.View.PageSize = 1
	if _, total, err := c.viewService.RunConfig(ctx, count, views.RunContext{QueryParams: rc.QueryParams, Page: 1, CreatedByID: rc.CreatedByID}); err != nil {
		c.LogFailure(err, "error counting what a view's filters find", "viewID", cfg.View.ID)
	} else {
		data["total"], answer["total"] = total, total
	}
	var buf bytes.Buffer
	if err := c.templateService.RenderNamed(&buf, "view_exposed_filters", data, "dynamic/list.html", "pagination.html"); err != nil {
		c.LogFailure(err, "error rendering a view's filters", "viewID", cfg.View.ID)
		httputil.InternalServerError(w)
		return
	}
	answer["html"] = buf.String()
	w.Header().Set("Cache-Control", "no-store")
	httputil.JSON(w, answer, http.StatusOK)
}

// glossaryLetterURL builds a glossary bar link: the current query minus "page"
// (reset on letter switch) and "letter", so other params such as active
// exposed filters are preserved.
func glossaryLetterURL(baseURL string, current url.Values, letter string) string {
	params := url.Values{}
	for k, vs := range current {
		if k == "page" || k == "letter" {
			continue
		}
		params[k] = vs
	}
	params.Set("letter", letter)
	return baseURL + "?" + params.Encode()
}

// ViewPageFallback serves an admin-created View page (GET /{view.URLPath})
// when the slug lookup finds no node. It adds only an indexed lookup to the
// 404 path. url_path may have several segments; literal routes in router.go
// always take precedence, so a View can't shadow them.
func (c *DynamicContentController) ViewPageFallback(w http.ResponseWriter, r *http.Request) bool {
	path := strings.Trim(r.URL.Path, "/")
	if path == "" {
		return false
	}
	ctx := r.Context()
	view, argUser, ok := c.viewPageOf(ctx, path)
	if !ok {
		return false
	}
	contextUserID := 0
	if argUser != nil {
		contextUserID = argUser.ID
	}
	// Disabled views are 404 for visitors, but admins/moderators can open them
	// to check the design (same gate as RequireVisibleOrModerator).
	user, _ := c.GetCurrentUser(r)
	if !c.IsViewVisible(r.Context(), view, user) {
		return false
	}
	unpublishedPreview := view.Status != 1
	// Only page displays have a page; other displays' URLPath is never
	// resolved.
	if view.DisplayType != entity.ViewDisplayTypePage {
		return false
	}
	// Comment views have their own, simpler render path (see
	// renderCommentViewPage).
	if view.BaseEntity == entity.ViewBaseEntityComment {
		return c.renderCommentViewPage(w, r, view, unpublishedPreview)
	}
	if view.IsTerm() {
		return c.renderTermViewPage(w, r, view, unpublishedPreview)
	}
	state, err := c.viewStateOf(ctx, *view)
	if err != nil {
		c.LogFailure(err, "error resolving effective view settings", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}
	// The View in the page's language: its title and meta description.
	localized := entity.LocalizeView(i18n.FromContext(ctx), state.View)
	view = &localized

	page := c.GetPageNumber(r)
	isAjax := r.Header.Get("X-Requested-With") == "XMLHttpRequest"
	queryParams := QueryFilterValues(r.URL.Query())

	rc := views.RunContext{QueryParams: queryParams, Page: page, CreatedByID: contextUserID}
	if queryParams[viewFiltersParam] != "" {
		c.renderViewFilters(w, r, state, rc, path)
		return true
	}

	nodes, total, err := c.viewService.RunConfig(ctx, state, rc)
	if err != nil {
		c.LogFailure(err, "error running view", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}
	// The list - the View's fields and each node's values for them
	// (views.BuildContentList, as for its block and its preview); a page
	// shows the nodes' titles, not their alternative titles.
	viewFields := state.Fields
	listFields, items, err := views.BuildContentList(ctx, c.contentListSources(), view.ID, viewFields, nodes)
	if err != nil {
		c.LogFailure(err, "error building the view's list", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}
	// Exposed-filters form (and the visitors' choice of sort, last);
	// skipped for AJAX requests since the form is outside the re-rendered
	// list body. The run applies the filters and sorts.
	var exposedParams []string
	var exposedFields []exposedFilterFormField
	for _, f := range state.Filters {
		if f.Exposed && f.ExposedParam != "" {
			exposedParams = append(exposedParams, f.ExposedParam)
		}
	}
	if len(state.Sorts.Exposed()) > 0 {
		exposedParams = append(exposedParams, entity.ViewSortParam)
	}
	if !isAjax {
		exposedFields = c.viewFilterForm(ctx, state, rc)
	}

	label, pageSEO := viewPageSEO(view, argUser, exposedParams, path, page, r.URL.Query())
	data := c.GetCommonData(r)
	data["title"] = label
	c.setPathTrail(data, "/"+path, label)
	data["pageSEO"] = pageSEO
	data["viewUnpublished"] = unpublishedPreview
	data["exposedFilters"] = exposedFields
	data["viewURLPath"] = path
	maps.Copy(data, views.ContentListData(*view, listFields, items, c.resolveCarouselLinkURLs(ctx, view.CarouselLinkFieldStorageIDValue(), nodes)))
	data["total"] = total
	data["showPagination"] = view.ShowPagination
	pager := pagination.New(page, total, view.PageSize, "/"+path, r.URL.Query())
	data["pagination"] = pager
	// paginationAjax - read by app.js's initViewPagination to decide whether
	// to intercept pager clicks.
	data["paginationAjax"] = view.ShowPagination && view.PaginationAjax

	// Glossary bar; skipped for AJAX requests since it lives outside the
	// re-rendered list (the active letter is toggled client-side).
	if view.ShowGlossary && !isAjax {
		if glossaryItems, ok := c.viewGlossaryBar(ctx, state, queryParams, "/"+path, r.URL.Query()); ok {
			data["glossaryItems"] = glossaryItems
		}
	}
	data["showGlossary"] = view.ShowGlossary
	data["activeLetter"] = strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("letter")))

	// Theme template (ViewDisplayDef.ThemeTemplate): the list body comes
	// from the theme's views/<name>.html instead of the field grid.
	if view.ThemeTemplate != "" {
		var themePager *pagination.Pagination
		if view.ShowPagination {
			themePager = pager
		}
		html, ok, err := c.renderThemeViewList(ctx, view.ThemeTemplate, listFields, nodes, total, themePager)
		if err != nil {
			c.LogFailure(err, "error rendering view page theme template", "viewID", view.ID)
		} else if ok {
			data["themeListHTML"] = html
		}
	}

	// AJAX pagination fetches the same "?page=N" URL with X-Requested-With;
	// respond with just the list and pager fragment.
	if isAjax {
		var buf bytes.Buffer
		withRequestContext(r.Context(), data)
		if err := c.templateService.RenderNamed(&buf, "view_list_body", data, "dynamic/list.html", "pagination.html"); err != nil {
			c.LogFailure(err, "error rendering view list fragment", "viewID", view.ID)
			httputil.InternalServerError(w)
			return true
		}
		httputil.JSON(w, map[string]any{"html": buf.String()}, http.StatusOK)
		return true
	}

	c.RenderOrFail(w, r, "dynamic/list.html", data)
	return true
}

// viewPageOf - the View display at path, and the user its path argument
// names ("articles/%": a user's alias, used by the created_by contextual
// filter; nil - none); false - none (an unknown or blocked user too, a
// 404), or path is the literal pattern itself, not a value.
func (c *DynamicContentController) viewPageOf(ctx context.Context, path string) (*entity.ViewDisplayDef, *entity.User, bool) {
	view, err := c.viewService.ViewByURLPath(ctx, path)
	if err == nil {
		return view, nil, !strings.Contains(view.URLPath, entity.ViewURLArgument)
	}
	c.LogFailure(err, "loading the View display by its address", "path", path)
	view, arg, err := c.viewService.ViewByURLArgument(ctx, path)
	if err != nil {
		return nil, nil, false
	}
	u, err := c.userService.FindBySlug(ctx, entity.UserSlugFromAlias(arg))
	if err != nil || u == nil || u.Status == entity.UserStatusBlocked {
		return nil, nil, false
	}
	return view, u, true
}

// viewStateOf - view as its page shows it (views.Service.PublishedConfig:
// once published, its published snapshot for every viewer, admins
// included - the live state only through the admin preview; never
// published, live): View - its settings resolved (identity fields
// unchanged).
func (c *DynamicContentController) viewStateOf(ctx context.Context, view entity.ViewDisplayDef) (views.Config, error) {
	return c.viewService.PublishedConfig(ctx, view)
}

// viewGlossaryBar - the glossary bar's letters with their links (base -
// the page's address, current - its query); false - it failed (logged:
// the page shows without the bar).
func (c *DynamicContentController) viewGlossaryBar(ctx context.Context, st views.Config, queryParams map[string]string, base string, current url.Values) ([]viewGlossaryItem, bool) {
	glossary, err := c.viewService.GlossaryOf(ctx, st, queryParams)
	if err != nil {
		c.LogFailure(err, "error computing view glossary", "viewID", st.View.ID)
		return nil, false
	}
	items := make([]viewGlossaryItem, len(glossary))
	for i, g := range glossary {
		items[i] = viewGlossaryItem{GlossaryItem: g, URL: glossaryLetterURL(base, current, g.Letter)}
	}
	return items, true
}

// viewPageSEO - a View page's heading and SEO: MetaTitle/MetaDescription
// override Label; %1 in the label/meta title is the URL argument's user
// name; the canonical and Open Graph address - the page's own
// (viewCanonicalURL: path, its glossary letter and page); NoIndex when an
// exposed filter is active (filtered URLs have no unique content).
func viewPageSEO(view *entity.ViewDisplayDef, argUser *entity.User, exposedParams []string, path string, page int, query url.Values) (string, entity.PageSEO) {
	label, metaTitle := view.Label, view.MetaTitle
	if argUser != nil {
		label = strings.ReplaceAll(label, "%1", argUser.Username)
		metaTitle = strings.ReplaceAll(metaTitle, "%1", argUser.Username)
	}
	canonical := viewCanonicalURL(path, page, query)
	pageSEO := entity.PageSEO{Title: label, Canonical: canonical, OGURL: canonical}
	if metaTitle != "" {
		pageSEO.Title = metaTitle
	}
	if view.MetaDescription != "" {
		pageSEO.Description = view.MetaDescription
	}
	if len(exposedParams) > 0 && filterParamActive(query, exposedParams...) {
		pageSEO.NoIndex = true
	}
	return label, pageSEO
}

// viewCanonicalURL - a View page's address for its canonical link and
// og:url: path (without the query) with the glossary letter and the page
// above 1 kept; the rest - exposed filters and sorting (those pages are
// noindex), tracking parameters - left out, so they don't make copies of
// the list for search engines.
func viewCanonicalURL(path string, page int, query url.Values) string {
	v := url.Values{}
	if letter := strings.TrimSpace(query.Get("letter")); letter != "" {
		v.Set("letter", letter)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	u := entity.NewSystemSettings().Domain + "/" + strings.Trim(path, "/")
	if enc := v.Encode(); enc != "" {
		u += "?" + enc
	}
	return u
}

// renderCommentViewPage is ViewPageFallback's path for comment-based Views
// (as visitors see them: views.Service.PublishedConfig). It is
// intentionally simpler: no glossary, no AJAX pagination and no
// exposed-filters form.
func (c *DynamicContentController) renderCommentViewPage(w http.ResponseWriter, r *http.Request, display *entity.ViewDisplayDef, unpublishedPreview bool) bool {
	ctx := r.Context()

	page := c.GetPageNumber(r)
	queryParams := QueryFilterValues(r.URL.Query())

	cfg, err := c.viewService.PublishedConfig(ctx, *display)
	if err != nil {
		c.LogFailure(err, "error resolving comment view settings", "viewID", display.ID)
		httputil.InternalServerError(w)
		return true
	}
	view := &cfg.View
	comments, total, err := c.viewService.RunCommentConfig(ctx, cfg, views.RunContext{QueryParams: queryParams, Page: page})
	if err != nil {
		c.LogFailure(err, "error running comment view", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}

	// viewFields - the display's field selection, used by both list and
	// table styles in comment_list.html.
	viewFields := cfg.Fields

	_, pageSEO := viewPageSEO(view, nil, nil, view.URLPath, page, r.URL.Query())

	data := c.GetCommonData(r)
	maps.Copy(data, views.CommentListData(ctx, *view, viewFields, comments))
	data["total"] = total
	data["title"] = view.Label
	c.setPathTrail(data, "/"+view.URLPath, view.Label)
	data["pageSEO"] = pageSEO
	data["viewUnpublished"] = unpublishedPreview
	data["viewURLPath"] = view.URLPath
	data["showPagination"] = view.ShowPagination
	pager := pagination.New(page, total, view.PageSize, "/"+view.URLPath, r.URL.Query())
	data["pagination"] = pager
	if view.ThemeTemplate != "" {
		var themePager *pagination.Pagination
		if view.ShowPagination {
			themePager = pager
		}
		html, ok, err := c.renderThemeCommentViewList(r.Context(), view.ThemeTemplate, comments, total, themePager)
		if err != nil {
			c.LogFailure(err, "error rendering comment view theme template", "viewID", view.ID)
		} else if ok {
			data["themeListHTML"] = html
		}
	}

	c.RenderOrFail(w, r, "dynamic/comment_list.html", data)
	return true
}

// isChoiceOperator - an operator an exposed choice filter has a control
// for: eq (one option), in and not_in (several).
func isChoiceOperator(op entity.ViewFilterOperator) bool {
	return op == entity.ViewFilterOperatorEq || op == entity.ViewFilterOperatorIn || op == entity.ViewFilterOperatorNotIn
}

// QueryFilterValues - each query parameter's value (a View's exposed
// filters, its contextual arguments, the glossary letter); a parameter
// repeated - ticked checkboxes of an in filter - its non-empty values
// joined with ",", the form the filters and the pager take.
func QueryFilterValues(q url.Values) map[string]string {
	values := make(map[string]string, len(q))
	for k, vs := range q {
		var kept []string
		for _, v := range vs {
			if v != "" {
				kept = append(kept, v)
			}
		}
		switch {
		case len(kept) > 1:
			values[k] = strings.Join(kept, ",")
		case len(kept) == 1:
			values[k] = kept[0]
		case len(vs) > 0:
			values[k] = ""
		}
	}
	return values
}
