package viewquery

import (
	"context"
	"fmt"
	mathrand "math/rand"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluedate"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/predicate"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// dateRow - a row of a View listing its items at each of their dates
// (ViewRunParams.EachDate): the node and the date; nil - the node has
// none and is listed once.
type dateRow struct {
	nodeID int
	date   *entity.DateValue
}

// splitDateFilters - filters without those each date must pass (on the
// View's each-date field fieldID itself), and those. "Empty" and "not
// empty" stay: they are of the item, as are a filter of the field in its
// blocks and a contextual one.
func splitDateFilters(filters entity.ViewFilterDefs, fieldID int) (rest, ofDate entity.ViewFilterDefs) {
	for _, f := range filters {
		own := f.FieldStorageID != nil && *f.FieldStorageID == fieldID && f.ViaFieldStorageID == nil && !f.Contextual &&
			f.Operator != entity.ViewFilterOperatorEmpty && f.Operator != entity.ViewFilterOperatorNotEmpty
		if own {
			ofDate = append(ofDate, f)
		} else {
			rest = append(rest, f)
		}
	}
	return rest, ofDate
}

// dateConditions - what each date must pass: the conditions of filters
// (splitDateFilters); an exposed one without a value is none.
func dateConditions(filters entity.ViewFilterDefs, queryParams map[string]string) ([]predicate.FieldValueDate, error) {
	var conds []predicate.FieldValueDate
	now, zone := time.Now(), sitetime.Location()
	for _, f := range filters {
		if f.Operator.IsDateState() {
			cond := dateStateCond(f.Operator, now, zone)
			if f.Operator == entity.ViewFilterOperatorEnded {
				cond = fieldvaluedate.Not(cond)
			}
			conds = append(conds, cond)
			continue
		}
		value, ok := resolveViewFilterValue(f, queryParams)
		if !ok {
			continue
		}
		cond, err := dateFilterCond(f.Operator, value, f.ValueIsRelative)
		if err != nil {
			return nil, err
		}
		conds = append(conds, cond)
	}
	return conds, nil
}

// dateRowsOf - the rows of the nodes ids: each at each of its dates of
// field fieldID that pass filters, the earliest first; a node without
// dates once, unless a filter asks something of them. In the order of
// ids.
func dateRowsOf(ctx context.Context, client *generated.Client, ids []int, fieldID int, filters entity.ViewFilterDefs, queryParams map[string]string) ([]dateRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	conds, err := dateConditions(filters, queryParams)
	if err != nil {
		return nil, err
	}
	values, err := client.FieldValueDate.Query().
		Where(append(conds, fieldvaluedate.FieldIDEQ(fieldID), fieldvaluedate.RecordIDIn(ids...))...).
		Order(generated.Asc(fieldvaluedate.FieldValue), generated.Asc(fieldvaluedate.FieldDelta)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("the dates of the view's items: %w", err)
	}
	byNode := make(map[int][]entity.DateValue, len(ids))
	for _, v := range values {
		d := entity.DateValue{Start: v.Value, WithTime: v.WithTime}
		if v.EndValue != nil {
			d.End = *v.EndValue
		}
		byNode[v.RecordID] = append(byNode[v.RecordID], d)
	}
	rows := make([]dateRow, 0, len(values))
	for _, id := range ids {
		dates := byNode[id]
		if len(dates) == 0 && len(conds) == 0 {
			rows = append(rows, dateRow{nodeID: id})
		}
		for i := range dates {
			rows = append(rows, dateRow{nodeID: id, date: &dates[i]})
		}
	}
	return rows, nil
}

// runEachDate - RunView of a View listing its items at each of their
// dates (params.EachDate): predicates - the items' conditions, ofDate -
// the filters each date must pass. The total, the skipped items and the
// pages count rows. Sorted in Go, like every View sorted by a field.
func (e *Engine) runEachDate(ctx context.Context, client *generated.Client, params entity.ViewRunParams, predicates []predicate.Node, ofDate entity.ViewFilterDefs, similar similarRanking) (entity.Nodes, int, error) {
	sorts := params.Sorts
	if similar == nil {
		sorts = sortsOrDefault(sorts)
		predicates = append(predicates, viewedPredicates(sorts)...)
	}
	// By ID, a node's dates in their order: the sort is stable, so ties
	// keep this order on every page.
	ids, err := client.Node.Query().Where(predicates...).Order(generated.Asc(node.FieldID)).IDs(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("running the view: %w", err)
	}
	rows, err := dateRowsOf(ctx, client, ids, params.EachDate.ID, ofDate, params.QueryParams)
	if err != nil {
		return nil, 0, err
	}
	skip, offset, pageSize := pageWindow(params)
	total := max(len(rows)-skip, 0)
	if offset >= len(rows) {
		return entity.Nodes{}, total, nil
	}
	keys, err := sortKeysForCriteria(ctx, client, database.NewContentTypeRepository(e.client), sorts, ids)
	if err != nil {
		return nil, 0, err
	}
	keys = keysOfRows(keys, sorts, params.EachDate.ID)
	if similar != nil {
		keys = append(similar.sortKeys(), keys...)
	}
	rows = sortDateRows(rows, keys)
	rows = rows[offset:min(offset+pageSize, len(rows))]

	pageIDs := make([]int, len(rows))
	for i, r := range rows {
		pageIDs[i] = r.nodeID
	}
	nodes, _, err := nodesPage(ctx, client, pageIDs, 0, len(pageIDs))
	if err != nil {
		return nil, 0, err
	}
	// The nodes in the rows' order, one deleted meanwhile left out.
	next := 0
	for _, r := range rows {
		if next == len(nodes) || nodes[next].ID != r.nodeID {
			continue
		}
		if r.date != nil {
			nodes[next].AtDate = &entity.NodeDate{FieldStorageID: params.EachDate.ID, Field: params.EachDate.MachineName, Value: *r.date}
		}
		next++
	}
	return nodes, total, nil
}

// keysOfRows - the sort keys of sorts with those on the each-date field
// fieldID made the row's own date (ofRow), not the node's nearest one,
// and a random order - every row's own, not the node's.
func keysOfRows(keys []sortKey, sorts []entity.ViewRunSort, fieldID int) []sortKey {
	for i, s := range sorts {
		switch {
		case s.FieldStorage != nil:
			keys[i].ofRow = s.FieldStorage.ID == fieldID
		case s.Module == nil && s.Builtin == entity.ViewSortBuiltinRandom:
			keys[i].num, keys[i].ofRow = nil, true
		}
	}
	return keys
}

// sortDateRows - sortIDsByKeys for rows: the keys are of the rows'
// nodes, those ofRow - of the rows themselves (their dates; a random
// number each).
func sortDateRows(rows []dateRow, keys []sortKey) []dateRow {
	indices := make([]int, len(rows))
	for i := range rows {
		indices[i] = i
	}
	byRow := make([]sortKey, len(keys))
	for k, key := range keys {
		r := sortKey{isNum: key.isNum, isTime: key.isTime, desc: key.desc}
		switch {
		case key.isTime:
			r.tim = make(map[int]time.Time, len(rows))
		case key.isNum:
			r.num = make(map[int]float64, len(rows))
		default:
			r.str = make(map[int]string, len(rows))
		}
		for i, row := range rows {
			switch {
			case key.isTime && key.ofRow:
				if row.date != nil {
					r.tim[i] = row.date.Start
				}
			case key.isTime:
				r.tim[i] = key.tim[row.nodeID]
			case key.isNum && key.ofRow:
				r.num[i] = mathrand.Float64()
			case key.isNum:
				r.num[i] = key.num[row.nodeID]
			default:
				r.str[i] = key.str[row.nodeID]
			}
		}
		byRow[k] = r
	}
	out := make([]dateRow, 0, len(rows))
	for _, i := range sortIDsByKeys(indices, byRow) {
		out = append(out, rows[i])
	}
	return out
}
