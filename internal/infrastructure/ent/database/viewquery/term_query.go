package viewquery

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/dao"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/predicate"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// RunTermView implements entity.ViewQuery.RunTermView. Every matching
// term is read by its few columns (a site's vocabularies hold hundreds or
// thousands of terms, not millions) and ordered in Go - by the
// vocabulary's tree, by the name in the page's language - and then the
// page's terms are read whole. Without a sort criterion the terms are in
// their vocabulary's order.
func (e *Engine) RunTermView(ctx context.Context, params entity.ViewRunParams) (entity.TaxonomyTerms, int, error) {
	client := database.GetClient(ctx, e.client)

	predicates, impossible, err := termFilterPredicates(params.Filters, params.QueryParams, params.ContextTermID)
	if err != nil {
		return nil, 0, err
	}
	if impossible {
		return entity.TaxonomyTerms{}, 0, nil
	}
	matching, err := termRows(ctx, client, predicates...)
	if err != nil {
		return nil, 0, err
	}
	sorted, err := sortTerms(ctx, client, matching, params.Sorts)
	if err != nil {
		return nil, 0, err
	}

	skip, offset, pageSize := pageWindow(params)
	total := max(len(sorted)-skip, 0)
	if offset >= len(sorted) {
		return entity.TaxonomyTerms{}, total, nil
	}
	pageIDs := sorted[offset:min(offset+pageSize, len(sorted))]
	res, err := client.TaxonomyTermData.Query().
		Where(taxonomytermdata.IDIn(pageIDs...)).
		WithVocabulary().
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("RunTermView: the page's terms: %w", err)
	}
	byID := make(map[int]*generated.TaxonomyTermData, len(res))
	for _, t := range res {
		byID[t.ID] = t
	}
	// In the order found; one deleted since is left out.
	terms := make(entity.TaxonomyTerms, 0, len(pageIDs))
	for _, id := range pageIDs {
		if t, ok := byID[id]; ok {
			terms = append(terms, *dao.ToTaxonomyTermEntity(t))
		}
	}
	return terms, total, nil
}

// termRow - what ordering a term needs of it.
type termRow struct {
	id, vocabulary, parent, weight int
	name                           string
}

// termRows - the terms matching predicates, by their ordering columns,
// in their IDs' order.
func termRows(ctx context.Context, client *generated.Client, predicates ...predicate.TaxonomyTermData) ([]termRow, error) {
	res, err := client.TaxonomyTermData.Query().
		Where(predicates...).
		Order(generated.Asc(taxonomytermdata.FieldID)).
		Select(taxonomytermdata.FieldID, taxonomytermdata.FieldVid, taxonomytermdata.FieldParentID,
			taxonomytermdata.FieldWeight, taxonomytermdata.FieldName).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("RunTermView: the matching terms: %w", err)
	}
	rows := make([]termRow, len(res))
	for i, t := range res {
		rows[i] = termRow{id: t.ID, vocabulary: t.Vid, weight: t.Weight, name: t.Name}
		if t.ParentID != nil {
			rows[i].parent = *t.ParentID
		}
	}
	return rows, nil
}

// termFilterPredicates is buildFilterPredicates' counterpart for base
// entity "term": every filter is a builtin, one predicate each,
// AND-combined. impossible - a filter on the current term without one
// (an empty result, not an unfiltered one).
func termFilterPredicates(filters entity.ViewFilterDefs, queryParams map[string]string, contextTermID int) (predicates []predicate.TaxonomyTermData, impossible bool, err error) {
	for _, f := range filters {
		switch {
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Contextual:
			if contextTermID <= 0 {
				return nil, true, nil
			}
			predicates = append(predicates, taxonomytermdata.ParentID(contextTermID))
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Operator == entity.ViewFilterOperatorEmpty:
			predicates = append(predicates, taxonomytermdata.ParentIDIsNil())
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Operator == entity.ViewFilterOperatorNotEmpty:
			predicates = append(predicates, taxonomytermdata.ParentIDNotNil())
		case f.BuiltinField == entity.ViewFilterBuiltinTermVocabulary:
			value, ok := resolveViewFilterValue(f, queryParams)
			if !ok {
				continue
			}
			ids, err := parseIntList(value)
			if err != nil {
				return nil, false, fmt.Errorf("RunTermView: invalid term_vocabulary filter value %q: %w", value, err)
			}
			predicates = append(predicates, taxonomytermdata.VidIn(ids...))
		default:
			return nil, false, fmt.Errorf("RunTermView: unknown filter %q %q", f.BuiltinField, f.Operator)
		}
	}
	return predicates, false, nil
}

// sortTerms - the IDs of terms in the order of sorts (none - the
// vocabulary's tree), the next criterion breaking the previous one's
// ties, the IDs the last ones.
func sortTerms(ctx context.Context, client *generated.Client, terms []termRow, sorts []entity.ViewRunSort) ([]int, error) {
	if len(sorts) == 0 {
		sorts = []entity.ViewRunSort{{Builtin: entity.ViewSortBuiltinTermTree, Direction: "asc"}}
	}
	ids := make([]int, len(terms))
	for i, t := range terms {
		ids[i] = t.id
	}
	keys := make([]sortKey, 0, len(sorts))
	for _, s := range sorts {
		desc := s.Direction == "desc"
		switch s.Builtin {
		case entity.ViewSortBuiltinTermTree:
			positions, err := treePositions(ctx, client, terms)
			if err != nil {
				return nil, err
			}
			keys = append(keys, sortKey{num: positions, isNum: true, desc: desc})
		case entity.ViewSortBuiltinTermName:
			lang := i18n.FromContext(ctx)
			names := make(map[int]string, len(terms))
			for _, t := range terms {
				names[t.id] = strings.ToLower(entity.TranslatedText(lang, entity.TextTermName, strconv.Itoa(t.id), t.name))
			}
			keys = append(keys, sortKey{str: names, desc: desc})
		default:
			return nil, fmt.Errorf("RunTermView: unknown sort %q", s.Builtin)
		}
	}
	return sortIDsByKeys(ids, keys), nil
}

// treePositions - each of terms' place in the order of its vocabularies'
// trees: the vocabularies by weight, then name; in each, a parent before
// its children, the children of one parent by weight, then name (the
// vocabulary's terms page's order). Every term of their vocabularies is
// read for it: a term's place depends on its ancestors'.
func treePositions(ctx context.Context, client *generated.Client, terms []termRow) (map[int]float64, error) {
	positions := make(map[int]float64, len(terms))
	if len(terms) == 0 {
		return positions, nil
	}
	var vocabularyIDs []int
	for _, t := range terms {
		if !slices.Contains(vocabularyIDs, t.vocabulary) {
			vocabularyIDs = append(vocabularyIDs, t.vocabulary)
		}
	}
	vocabularies, err := client.TaxonomyVocabulary.Query().
		Where(taxonomyvocabulary.IDIn(vocabularyIDs...)).
		Order(generated.Asc(taxonomyvocabulary.FieldWeight), generated.Asc(taxonomyvocabulary.FieldName), generated.Asc(taxonomyvocabulary.FieldID)).
		IDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("RunTermView: the terms' vocabularies: %w", err)
	}
	all, err := termRows(ctx, client, taxonomytermdata.VidIn(vocabularyIDs...))
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b termRow) int {
		return cmp.Or(cmp.Compare(a.weight, b.weight), cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.id, b.id))
	})
	known := make(map[int]bool, len(all))
	for _, t := range all {
		known[t.id] = true
	}
	// The children of each parent of each vocabulary, in order; a term
	// whose parent is gone counts as a top-level one.
	type parentKey struct{ vocabulary, parent int }
	children := map[parentKey][]int{}
	for _, t := range all {
		parent := t.parent
		if !known[parent] {
			parent = 0
		}
		k := parentKey{t.vocabulary, parent}
		children[k] = append(children[k], t.id)
	}
	order := make(map[int]int, len(all))
	var walk func(vocabulary, parent int)
	walk = func(vocabulary, parent int) {
		for _, id := range children[parentKey{vocabulary, parent}] {
			if _, seen := order[id]; seen {
				continue
			}
			order[id] = len(order)
			walk(vocabulary, id)
		}
	}
	for _, v := range vocabularies {
		walk(v, 0)
	}
	for _, t := range terms {
		p, ok := order[t.id]
		if !ok {
			// In a loop of parents: after the rest.
			p = len(all) + t.id
		}
		positions[t.id] = float64(p)
	}
	return positions, nil
}
