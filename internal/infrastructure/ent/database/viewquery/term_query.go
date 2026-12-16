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
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldrecord"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/predicate"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// RunTermView implements entity.ViewQuery.RunTermView. Every matching
// term is read by its few columns (a site's vocabularies hold hundreds or
// thousands of terms, not millions), filtered by its number of items and
// ordered in Go - by the vocabulary's tree, by the name in the page's
// language, by the number - and then the page's terms are read whole.
// Without a sort criterion the terms are in their vocabulary's order.
func (e *Engine) RunTermView(ctx context.Context, params entity.ViewRunParams) (entity.TaxonomyTerms, int, error) {
	client := database.GetClient(ctx, e.client)

	tf, err := termFilterPredicates(ctx, client, params)
	if err != nil {
		return nil, 0, err
	}
	if tf.impossible {
		return entity.TaxonomyTerms{}, 0, nil
	}
	matching, err := termRows(ctx, client, tf.predicates...)
	if err != nil {
		return nil, 0, err
	}
	var counts map[int]int
	if len(tf.byCount) > 0 || slices.ContainsFunc(params.Sorts, func(s entity.ViewRunSort) bool { return s.Builtin == entity.ViewSortBuiltinTermCount }) {
		ids := make([]int, len(matching))
		for i, t := range matching {
			ids[i] = t.id
		}
		if counts, err = database.TermItemCounts(ctx, client, ids, params.CountContentTypes); err != nil {
			return nil, 0, fmt.Errorf("RunTermView: %w", err)
		}
		matching = slices.DeleteFunc(matching, func(t termRow) bool { return !tf.countFits(counts[t.id]) })
	}
	sorted, err := sortTerms(ctx, client, matching, params.Sorts, counts)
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

// termFilters - the filters of a View of terms as RunTermView applies
// them: predicates, AND-combined; byCount - the bounds of the number of
// items (the filters by it, applied in Go); impossible - nothing can
// match (a filter on the current term without one, a field filter
// matching no term).
type termFilters struct {
	predicates []predicate.TaxonomyTermData
	byCount    []countBound
	impossible bool
}

// countBound - a filter by a term's number of items: at least min, at
// most max (-1 - no bound).
type countBound struct{ min, max int }

// countFits - a term on count items passes every filter by the number.
func (tf termFilters) countFits(count int) bool {
	for _, b := range tf.byCount {
		if count < b.min || (b.max >= 0 && count > b.max) {
			return false
		}
	}
	return true
}

// termFilterPredicates is buildFilterPredicates' counterpart for base
// entity "term": the builtins and the vocabularies' fields (a field
// filter's records - fieldFilterRecords - as their terms), one predicate
// each, AND-combined; the filters by the number of items as bounds. An
// exposed filter without its parameter is left out.
func termFilterPredicates(ctx context.Context, client *generated.Client, params entity.ViewRunParams) (termFilters, error) {
	var tf termFilters
	for _, f := range params.Filters {
		presence := f.Operator == entity.ViewFilterOperatorEmpty || f.Operator == entity.ViewFilterOperatorNotEmpty
		value, hasValue := "", true
		if !presence && !f.Operator.IsDateState() && !f.Contextual {
			value, hasValue = resolveViewFilterValue(f, params.QueryParams)
		}
		switch {
		case !hasValue:
			continue
		case f.FieldStorageID != nil:
			fs, ok := params.FieldStorages[*f.FieldStorageID]
			if !ok {
				return tf, fmt.Errorf("RunTermView: missing FieldStorageDef for field_storage_id %d", *f.FieldStorageID)
			}
			records, exclude, err := fieldFilterRecords(ctx, client, fs, f, value)
			if err != nil {
				return tf, err
			}
			ids, err := termsOfRecords(ctx, client, records)
			if err != nil {
				return tf, err
			}
			if exclude {
				if len(ids) > 0 {
					tf.predicates = append(tf.predicates, taxonomytermdata.IDNotIn(ids...))
				}
				continue
			}
			if len(ids) == 0 {
				tf.impossible = true
				return tf, nil
			}
			tf.predicates = append(tf.predicates, taxonomytermdata.IDIn(ids...))
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Contextual:
			if params.ContextTermID <= 0 {
				tf.impossible = true
				return tf, nil
			}
			tf.predicates = append(tf.predicates, taxonomytermdata.ParentID(params.ContextTermID))
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Operator == entity.ViewFilterOperatorEmpty:
			tf.predicates = append(tf.predicates, taxonomytermdata.ParentIDIsNil())
		case f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Operator == entity.ViewFilterOperatorNotEmpty:
			tf.predicates = append(tf.predicates, taxonomytermdata.ParentIDNotNil())
		case f.BuiltinField == entity.ViewFilterBuiltinTermVocabulary:
			ids, err := parseIntList(value)
			if err != nil {
				return tf, fmt.Errorf("RunTermView: invalid term_vocabulary filter value %q: %w", value, err)
			}
			tf.predicates = append(tf.predicates, taxonomytermdata.VidIn(ids...))
		case f.BuiltinField == entity.ViewFilterBuiltinTermCount:
			bound, err := countBoundOf(f.Operator, value)
			if err != nil {
				return tf, err
			}
			tf.byCount = append(tf.byCount, bound)
		default:
			return tf, fmt.Errorf("RunTermView: unknown filter %q %q", f.BuiltinField, f.Operator)
		}
	}
	return tf, nil
}

// countBoundOf - the bound of a filter by the number of items with
// operator op and value (a whole number for gte and lte).
func countBoundOf(op entity.ViewFilterOperator, value string) (countBound, error) {
	switch op {
	case entity.ViewFilterOperatorNotEmpty:
		return countBound{min: 1, max: -1}, nil
	case entity.ViewFilterOperatorEmpty:
		return countBound{min: 0, max: 0}, nil
	case entity.ViewFilterOperatorGte, entity.ViewFilterOperatorLte:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return countBound{}, fmt.Errorf("RunTermView: invalid term_count filter value %q: %w", value, err)
		}
		if op == entity.ViewFilterOperatorGte {
			return countBound{min: n, max: -1}, nil
		}
		return countBound{min: 0, max: n}, nil
	}
	return countBound{}, fmt.Errorf("RunTermView: term_count with %q", op)
}

// termRecordBatch - how many records termsOfRecords asks about in a
// query.
const termRecordBatch = 5000

// termsOfRecords - the terms whose field records are among records (a
// node's record left out), each once.
func termsOfRecords(ctx context.Context, client *generated.Client, records []int) ([]int, error) {
	var ids []int
	for chunk := range slices.Chunk(dedupeInts(records), termRecordBatch) {
		rows, err := client.FieldRecord.Query().
			Where(fieldrecord.IDIn(chunk...), fieldrecord.TermIDNotNil()).
			Select(fieldrecord.FieldTermID).
			All(ctx)
		if err != nil {
			return nil, fmt.Errorf("RunTermView: the terms of %d field records: %w", len(chunk), err)
		}
		for _, r := range rows {
			if r.TermID != nil {
				ids = append(ids, *r.TermID)
			}
		}
	}
	return dedupeInts(ids), nil
}

// sortTerms - the IDs of terms in the order of sorts (none - the
// vocabulary's tree), the next criterion breaking the previous one's
// ties, the IDs the last ones; counts - the terms' numbers of items (a
// sort by the number's).
func sortTerms(ctx context.Context, client *generated.Client, terms []termRow, sorts []entity.ViewRunSort, counts map[int]int) ([]int, error) {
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
		case entity.ViewSortBuiltinTermCount:
			numbers := make(map[int]float64, len(terms))
			for _, t := range terms {
				numbers[t.id] = float64(counts[t.id])
			}
			keys = append(keys, sortKey{num: numbers, isNum: true, desc: desc})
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
