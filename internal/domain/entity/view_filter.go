package entity

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// ViewFilterOperator - the comparison a ViewFilterDef applies. The
// allowed subset depends on the target field's type (or builtin).
type ViewFilterOperator string

// The filter operators (ViewFilterOperator).
const (
	ViewFilterOperatorEq ViewFilterOperator = "eq"
	ViewFilterOperatorIn ViewFilterOperator = "in"
	// ViewFilterOperatorNotIn - "has none of these values" (same
	// comma-separated Value as In). Nodes with no value also match.
	ViewFilterOperatorNotIn    ViewFilterOperator = "not_in"
	ViewFilterOperatorContains ViewFilterOperator = "contains"
	ViewFilterOperatorGte      ViewFilterOperator = "gte"
	ViewFilterOperatorLte      ViewFilterOperator = "lte"
	// ViewFilterOperatorEmpty/NotEmpty - the generic field has no value /
	// has a value; no Value needed. Not offered for builtins, which
	// always have a value (see service.validOperatorsForBuiltin).
	ViewFilterOperatorEmpty    ViewFilterOperator = "empty"
	ViewFilterOperatorNotEmpty ViewFilterOperator = "not_empty"
	// ViewFilterOperatorOngoing/NotEnded/Ended - a date field's value is
	// going on now / hasn't ended (going on or to come) / has ended, by
	// DateValue.Ended and Ongoing (a date without a time - by the site's
	// today); a field with several dates - any of them going on or not
	// ended, all of them ended. No Value needed.
	ViewFilterOperatorOngoing  ViewFilterOperator = "ongoing"
	ViewFilterOperatorNotEnded ViewFilterOperator = "not_ended"
	ViewFilterOperatorEnded    ViewFilterOperator = "ended"
	// ViewFilterOperatorStartsWith - case-insensitive prefix match backing
	// the glossary letter filter (ViewDisplayDef.ShowGlossary). Not
	// selectable in the admin UI: only service.glossaryLetterFilter
	// builds it, bypassing validateFilter.
	ViewFilterOperatorStartsWith ViewFilterOperator = "starts_with"
	// ViewFilterOperatorReferencedByCurrent/RelatedToCurrent - only for a
	// Contextual filter on a FieldTypeReference field: nodes the current
	// node references via that field; RelatedToCurrent also includes
	// nodes referencing the current one via the same field (a symmetric
	// relation editable from either side).
	ViewFilterOperatorReferencedByCurrent ViewFilterOperator = "referenced_by_current"
	ViewFilterOperatorRelatedToCurrent    ViewFilterOperator = "related_to_current"
	// ViewFilterOperatorIsProfileUser - only for a Contextual filter on a
	// FieldTypeUser field: nodes naming the user of the page (a profile
	// tab's user, the user of a %-address View) in that field.
	ViewFilterOperatorIsProfileUser ViewFilterOperator = "is_profile_user"
	// ViewFilterOperatorSameAsCurrent - only for a Contextual filter on a
	// field with options (a list, a taxonomy, a boolean): nodes with a
	// value the current node has in that field - "similar homes" of the
	// same deal. The current node without a value - nothing.
	ViewFilterOperatorSameAsCurrent ViewFilterOperator = "same_as_current"
)

// ReadsCurrent - o takes its value from the page being rendered, never
// from Value: a filter with it is Contextual, one without it on a field
// is not (views.CheckFilter).
func (o ViewFilterOperator) ReadsCurrent() bool {
	switch o {
	case ViewFilterOperatorReferencedByCurrent, ViewFilterOperatorRelatedToCurrent,
		ViewFilterOperatorIsProfileUser, ViewFilterOperatorSameAsCurrent:
		return true
	}
	return false
}

// IsDateState - o is one of the date state operators (ongoing, not
// ended, ended): it takes no value.
func (o ViewFilterOperator) IsDateState() bool {
	return o == ViewFilterOperatorOngoing || o == ViewFilterOperatorNotEnded || o == ViewFilterOperatorEnded
}

// ViewFilterBuiltinField - built-in columns (or pseudo-columns) a
// ViewFilterDef targets when FieldStorageID is nil.
type ViewFilterBuiltinField string

// The built-in filter targets: the node's, then the comment base
// entity's.
const (
	ViewFilterBuiltinStatus       ViewFilterBuiltinField = "status"
	ViewFilterBuiltinOnModeration ViewFilterBuiltinField = "on_moderation"
	// ViewFilterBuiltinPromote / ViewFilterBuiltinSticky - Node.Promote
	// ("on the front page") and Node.Sticky; Value "1" or "0".
	ViewFilterBuiltinPromote   ViewFilterBuiltinField = "promote"
	ViewFilterBuiltinSticky    ViewFilterBuiltinField = "sticky"
	ViewFilterBuiltinCreatedBy ViewFilterBuiltinField = "created_by"
	ViewFilterBuiltinTitle     ViewFilterBuiltinField = "title"
	// ViewFilterBuiltinContentType - the node's type. Value is a content
	// type machine name (eq) or a comma-separated list (in). The only
	// way to scope a display to specific content types.
	ViewFilterBuiltinContentType ViewFilterBuiltinField = "content_type"
	// ViewFilterBuiltinSimilarToCurrentNode - Contextual builtin: the
	// published nodes sharing taxonomy terms with the current node, ranked
	// live (via taxonomy_index) by those terms weighted by rarity - the
	// fewer nodes have a term, the more it counts. Value - optional
	// vocabulary ID to compare only its terms; empty = every vocabulary.
	// Spans every type unless combined with a content_type filter; the
	// ranking replaces the View's order, its sort criteria break ties.
	ViewFilterBuiltinSimilarToCurrentNode ViewFilterBuiltinField = "similar_to_current_node"
	// ViewFilterBuiltinSharesTermsWithCurrentNode - Contextual builtin:
	// nodes sharing at least one taxonomy term with the current node (live,
	// via taxonomy_index). Value - optional vocabulary ID to restrict to;
	// empty = any vocabulary.
	ViewFilterBuiltinSharesTermsWithCurrentNode ViewFilterBuiltinField = "shares_terms_with_current"
	// ViewFilterBuiltinHasCurrentTerm - Contextual builtin for term
	// displays: nodes indexed under the term being rendered
	// (ViewRunParams.ContextTermID). No term in context = empty result.
	ViewFilterBuiltinHasCurrentTerm ViewFilterBuiltinField = "has_current_term"

	// Comment base entity builtins, mirroring the content ones where a
	// comment analog exists.
	ViewFilterBuiltinCommentStatus    ViewFilterBuiltinField = "comment_status"
	ViewFilterBuiltinCommentSubject   ViewFilterBuiltinField = "comment_subject"
	ViewFilterBuiltinCommentContent   ViewFilterBuiltinField = "comment_content"
	ViewFilterBuiltinCommentCreatedBy ViewFilterBuiltinField = "comment_created_by"
	// ViewFilterBuiltinCommentNodeType - the parent node's type; same
	// Value/operator convention as ViewFilterBuiltinContentType.
	ViewFilterBuiltinCommentNodeType ViewFilterBuiltinField = "comment_node_type"
	// ViewFilterBuiltinCommentIsReply - whether the comment is a reply
	// (ParentID set). Operator eq only, Value "0"/"1".
	ViewFilterBuiltinCommentIsReply ViewFilterBuiltinField = "comment_is_reply"

	// Term base entity builtins.

	// ViewFilterBuiltinTermVocabulary - the term's vocabulary: Value its
	// ID (eq) or a comma-separated list (in).
	ViewFilterBuiltinTermVocabulary ViewFilterBuiltinField = "term_vocabulary"
	// ViewFilterBuiltinTermParent - the term's parent: empty - a top-level
	// term, not_empty - one under another, eq (Contextual only) - one
	// right under the term being rendered (ViewRunParams.ContextTermID: a
	// term page's sections; no term in context - an empty result).
	ViewFilterBuiltinTermParent ViewFilterBuiltinField = "term_parent"
	// ViewFilterBuiltinTermCount - the term's number of items
	// (ViewFieldBuiltinTermCount): not_empty - it has some, empty - none,
	// gte/lte - at least/at most Value.
	ViewFilterBuiltinTermCount ViewFilterBuiltinField = "term_count"
)

// ReadsCurrentTerm - the filter's value is the term being rendered
// (ViewRunParams.ContextTermID): a display with one is rendered on a term
// page with that term.
func (f ViewFilterDef) ReadsCurrentTerm() bool {
	return f.Contextual && f.FieldStorageID == nil &&
		(f.BuiltinField == ViewFilterBuiltinHasCurrentTerm || f.BuiltinField == ViewFilterBuiltinTermParent)
}

// ViewFilterDef - one filter criterion of a ViewDisplayDef. Its value
// comes from exactly one source: fixed (Value), exposed (ExposedParam,
// read from the query string) or contextual (the current page).
type ViewFilterDef struct {
	ID int
	// ViewDisplayID - the owning ViewDisplayDef.ID.
	ViewDisplayID int
	// FieldStorageID nil means this filter reads BuiltinField instead
	// of a generic field.
	FieldStorageID *int
	// ViaFieldStorageID - a components field (FieldTypeComponents): FieldStorageID
	// is a field of its components' sets, and the filter keeps the nodes
	// with a component that matches; nil - the node's own field.
	ViaFieldStorageID *int
	BuiltinField      ViewFilterBuiltinField
	Operator          ViewFilterOperator
	// Value - the fixed filter value, used only when Exposed==false.
	Value string
	// ValueIsRelative - date fields only: Value is a relative expression
	// ("now", "+7 days", "-1 month") resolved against today on every
	// query (see ParseRelativeDate) instead of a literal "2006-01-02"
	// date. Not used for exposed filters.
	ValueIsRelative bool
	Exposed         bool
	// ExposedParam - the query parameter read when Exposed==true (e.g.
	// "category" for ?category=foo).
	ExposedParam string
	// ExposedLabel - the filter's label on the public exposed-filters
	// form. Empty falls back at render time (buildExposedFilterFields) to
	// the target field's label; never stored as a default.
	ExposedLabel string
	// FoundOnly - the choice visitors are offered (an exposed filter with
	// options: a vocabulary's terms, a list's, yes and no, a module's) has
	// only the values that find something with the display's other filters
	// as they are set: with a district chosen, its streets. The value
	// chosen stays in it. Kept only on such a filter
	// (views.OffersChoice).
	FoundOnly bool
	// OptionCounts - each option of that choice shows how many items it
	// finds with the other filters as they are set (ViewQuery.FilterFacets);
	// without FoundOnly an option finding none stays, shown as empty. Kept
	// only on a filter offering a choice (views.OffersChoice).
	OptionCounts bool
	// OptionImageFieldStorageID - a filter by a vocabulary's terms: an
	// image field of the vocabulary's field set, whose picture (in the
	// image style OptionImageStyle, "" - the original) each option shows;
	// nil - none.
	OptionImageFieldStorageID *int
	OptionImageStyle          string
	// ShowRange - an exposed number filter shows the smallest and the
	// largest value of its field among the items the other filters find,
	// those on the same field left out (ViewQuery.FilterFacets): "from 120
	// to 4500" beside a "from-to" pair.
	ShowRange bool
	// ShowSlider - the exposed number filters ("from", gte, and "to", lte)
	// of one field, both with ShowSlider, are shown as one slider with two
	// handles over the range found (the scale ends are the smallest and
	// the largest value among the items the filters on other fields find;
	// the step comes from the field's decimals). A handle at the end of the
	// scale means "no limit" and sends no parameter. Without both ends of
	// the pair, or without a script, the plain number fields stay. Kept
	// only on a number filter with gte or lte (views.ShowsSlider).
	ShowSlider bool
	// Contextual - the value comes from the current page instead of
	// Value/ExposedParam. Valid only for the created_by builtin, the
	// *_current builtins and field filters with an operator that
	// ReadsCurrent (enforced in views.CheckFilter); resolved
	// from ViewRunParams.Context*. Where no context exists (a page View, a
	// cache-time block render) the filter yields an empty result, not an
	// unfiltered one - see RunView.
	Contextual bool
	// SortOrder - position in the admin filter list and the public
	// exposed-filters form.
	SortOrder int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ViewFilterFacet - what an exposed filter is offered by the items the
// display's other filters find (ViewQuery.FilterFacets).
type ViewFilterFacet struct {
	// Counts - of a filter offering only what is found or counting its
	// options (FoundOnly, OptionCounts): per value it takes (a term's ID, a
	// list option's value, "true" or "false", a module's choice) the
	// number of items the other filters find with it, its own value left
	// out; a value none of them has is absent. Through a components field
	// an item counts once, whatever number of its components have it.
	Counts map[string]int
	// HasRange, Min, Max - of a number filter showing its range
	// (ShowRange): the smallest and the largest value of its field among
	// the items the filters on other fields find; HasRange false - none
	// of them has one.
	HasRange bool
	Min, Max float64
}

// ViewFilterDefs - a list of a display's filters.
type ViewFilterDefs []ViewFilterDef

// HasContextual reports whether any filter is Contextual. Such
// View-blocks can't be pre-rendered by CacheService and need a live
// per-request render.
func (fs ViewFilterDefs) HasContextual() bool {
	for _, f := range fs {
		if f.Contextual {
			return true
		}
	}
	return false
}

// ViewFilterBlankSuffix ends the parameter of the "show items without a
// value" checkbox beside a slider (ViewFilterDefs.BlankParam).
const ViewFilterBlankSuffix = "_blank"

// BlankParam - the query parameter of the checkbox "show items without a
// value" of the slider f is an end of: the parameter of the first slider
// filter on f's field (in the same components field), so both ends read
// the same one. "1" keeps the items that have no value of the field while
// a limit is set.
func (fs ViewFilterDefs) BlankParam(f ViewFilterDef) string {
	for _, o := range fs {
		if o.Exposed && o.ShowSlider && o.FieldStorageIDValue() == f.FieldStorageIDValue() && o.ViaFieldStorageIDValue() == f.ViaFieldStorageIDValue() {
			return o.ExposedParam + ViewFilterBlankSuffix
		}
	}
	return f.ExposedParam + ViewFilterBlankSuffix
}

var relativeDateExprRe = regexp.MustCompile(`^([+-]?\d+)\s*(days?|weeks?|months?|years?)$`)

// ParseRelativeDate resolves a relative date expression ("now", "+7
// days", "-1 month", "+2 weeks", "+1 year"; empty = "now") against
// today's date in the site time zone, returned as UTC midnight - the
// same date-only precision FieldValueDate stores, so comparisons match
// literal dates. Used by both the query layer and the save-time
// validator.
func ParseRelativeDate(expr string, now time.Time) (time.Time, error) {
	local := sitetime.In(now)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)

	expr = strings.ToLower(strings.TrimSpace(expr))
	if expr == "" || expr == "now" {
		return today, nil
	}
	m := relativeDateExprRe.FindStringSubmatch(expr)
	if m == nil {
		return time.Time{}, fmt.Errorf("invalid relative date expression %q (expected \"now\", \"+N days\", \"-N months\", etc.)", expr)
	}
	n, _ := strconv.Atoi(m[1])
	switch {
	case strings.HasPrefix(m[2], "day"):
		return today.AddDate(0, 0, n), nil
	case strings.HasPrefix(m[2], "week"):
		return today.AddDate(0, 0, n*7), nil
	case strings.HasPrefix(m[2], "month"):
		return today.AddDate(0, n, 0), nil
	default: // year(s)
		return today.AddDate(n, 0, 0), nil
	}
}

// FieldStorageIDValue - FieldStorageID, 0 when the filter targets a
// builtin.
func (f ViewFilterDef) FieldStorageIDValue() int {
	if f.FieldStorageID == nil {
		return 0
	}
	return *f.FieldStorageID
}

// Faceted - the filter's form control follows what the display's other
// filters find (ViewQuery.FilterFacets): exposed, offering only the
// options with results, counting them or showing its range.
func (f ViewFilterDef) Faceted() bool {
	return f.Exposed && (f.FoundOnly || f.OptionCounts || f.ShowRange || f.ShowSlider)
}

// OptionImageFieldStorageIDValue - OptionImageFieldStorageID, 0 for nil
// (templates).
func (f ViewFilterDef) OptionImageFieldStorageIDValue() int {
	if f.OptionImageFieldStorageID == nil {
		return 0
	}
	return *f.OptionImageFieldStorageID
}

// ViaFieldStorageIDValue - ViaFieldStorageID, 0 for nil (templates).
func (f ViewFilterDef) ViaFieldStorageIDValue() int {
	if f.ViaFieldStorageID == nil {
		return 0
	}
	return *f.ViaFieldStorageID
}

// Target - the filter's target as the admin's picker names it:
// "field:<storage>", "component:<components field>:<storage>" (ViaFieldStorageID)
// or "builtin:<name>".
func (f ViewFilterDef) Target() string {
	switch {
	case f.FieldStorageID != nil && f.ViaFieldStorageID != nil:
		return fmt.Sprintf("component:%d:%d", *f.ViaFieldStorageID, *f.FieldStorageID)
	case f.FieldStorageID != nil:
		return fmt.Sprintf("field:%d", *f.FieldStorageID)
	}
	return "builtin:" + string(f.BuiltinField)
}

// SortBySortOrder returns a copy sorted by SortOrder, ties broken by ID
// so equal SortOrders keep a deterministic order.
func (fs ViewFilterDefs) SortBySortOrder() ViewFilterDefs {
	sorted := make(ViewFilterDefs, len(fs))
	copy(sorted, fs)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0; j-- {
			a, b := sorted[j-1], sorted[j]
			if a.SortOrder < b.SortOrder || (a.SortOrder == b.SortOrder && a.ID <= b.ID) {
				break
			}
			sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
		}
	}
	return sorted
}
