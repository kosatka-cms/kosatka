package viewquery

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluebool"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluecomponent"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluelist"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluelistmulti"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluenumber"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluetaxonomy"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluetaxonomymulti"
)

// FilterFacets implements entity.ViewQuery.FilterFacets: per filter, the
// nodes the others find and what its field has among them.
func (e *Engine) FilterFacets(ctx context.Context, params entity.ViewRunParams) (map[string]entity.ViewFilterFacet, error) {
	client := database.GetClient(ctx, e.client)
	out := map[string]entity.ViewFilterFacet{}
	found := foundNodes{ctx: ctx, client: client, params: params, sets: map[string][]int{}}
	for _, f := range params.Filters {
		if !f.Faceted() || f.FieldStorageID == nil {
			continue
		}
		fs, ok := params.FieldStorages[*f.FieldStorageID]
		if !ok {
			return nil, fmt.Errorf("the filters' facets: missing FieldStorageDef for field_storage_id %d", *f.FieldStorageID)
		}
		var facet entity.ViewFilterFacet
		if f.FoundOnly || f.OptionCounts {
			ids, err := found.without(f.ExposedParam)
			if err != nil {
				return nil, err
			}
			if facet.Counts, err = countsOf(ctx, client, f, fs, ids); err != nil {
				return nil, err
			}
		}
		if f.ShowRange || f.ShowSlider {
			ids, err := found.without(sameFieldParams(params.Filters, f)...)
			if err != nil {
				return nil, err
			}
			if facet.Min, facet.Max, facet.HasRange, err = rangeOf(ctx, client, f, fs, ids); err != nil {
				return nil, err
			}
		}
		out[f.ExposedParam] = facet
	}
	for _, f := range params.ModuleFilters {
		if !f.Def.Exposed || (!f.Def.FoundOnly && !f.Def.OptionCounts) || !f.Filter.Choice() {
			continue
		}
		ids, err := found.without(f.Def.ExposedParam)
		if err != nil {
			return nil, err
		}
		counts := map[string]int{}
		if len(ids) > 0 {
			choices, err := f.Filter.Choices(ctx, ids)
			if err != nil {
				return nil, fmt.Errorf("the values found of %s: %w", f.Filter.Key, err)
			}
			for _, v := range choices {
				counts[v]++
			}
		}
		out[f.Def.ExposedParam] = entity.ViewFilterFacet{Counts: counts}
	}
	return out, nil
}

// foundNodes - the nodes the filters of params find, some of the exposed
// ones left out; each set is asked once.
type foundNodes struct {
	ctx    context.Context
	client *generated.Client
	params entity.ViewRunParams
	// sets - by the parameters left out that have a value, sorted and
	// joined.
	sets map[string][]int
}

// without - the nodes found with the exposed parameters left out (those
// with a value: the others restrict nothing), each once.
func (n *foundNodes) without(left ...string) ([]int, error) {
	var out []string
	for _, p := range left {
		if n.params.QueryParams[p] != "" {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	key := strings.Join(out, "\x00")
	if ids, ok := n.sets[key]; ok {
		return ids, nil
	}
	params := n.params
	if len(out) > 0 {
		params.QueryParams = maps.Clone(n.params.QueryParams)
		for _, p := range out {
			delete(params.QueryParams, p)
		}
	}
	ids, err := matchingNodeIDs(n.ctx, n.client, params)
	if err != nil {
		return nil, err
	}
	n.sets[key] = dedupeInts(ids)
	return n.sets[key], nil
}

// sameFieldParams - the parameters of the exposed filters on f's field
// (in the same components field, if any): the ends of a "from-to" pair.
func sameFieldParams(filters entity.ViewFilterDefs, f entity.ViewFilterDef) []string {
	var out []string
	for _, o := range filters {
		if o.Exposed && o.FieldStorageIDValue() == f.FieldStorageIDValue() && o.ViaFieldStorageIDValue() == f.ViaFieldStorageIDValue() {
			out = append(out, o.ExposedParam)
		}
	}
	return out
}

// idsPerQuery - how many node IDs one query of the facets takes: a
// server takes 65535 parameters, and a page without filters finds every
// node of the list.
const idsPerQuery = 10000

// valueColumn - the table and the column of the values of a field of
// type fs that a filter offers as options; false - it has none.
func valueColumn(fs entity.FieldStorageDef) (table, column string, ok bool) {
	switch fs.FieldType {
	case entity.FieldTypeTaxonomy:
		if fs.Multiple() {
			return fieldvaluetaxonomymulti.Table, fieldvaluetaxonomymulti.FieldTermID, true
		}
		return fieldvaluetaxonomy.Table, fieldvaluetaxonomy.FieldTermID, true
	case entity.FieldTypeList:
		if fs.Multiple() {
			return fieldvaluelistmulti.Table, fieldvaluelistmulti.FieldValue, true
		}
		return fieldvaluelist.Table, fieldvaluelist.FieldValue, true
	case entity.FieldTypeBool:
		return fieldvaluebool.Table, fieldvaluebool.FieldValue, true
	case entity.FieldTypeNumber:
		return fieldvaluenumber.Table, fieldvaluenumber.FieldValue, true
	}
	return "", "", false
}

// valuesOf - the FROM and WHERE of a query of the values of field fs of
// some nodes (their components' in f's components field, if it is in
// one), the table's alias v, and its arguments: the node IDs come last.
func valuesOf(f entity.ViewFilterDef, fs entity.FieldStorageDef, table string, some []int) (string, []any) {
	marks := strings.TrimSuffix(strings.Repeat("?,", len(some)), ",")
	args := make([]any, 0, len(some)+2)
	var from string
	if f.ViaFieldStorageID != nil {
		from = fmt.Sprintf("FROM %s c JOIN %s v ON v.record_id = c.%s AND v.field_id = ? WHERE c.field_id = ? AND c.record_id IN (%s)",
			fieldvaluecomponent.Table, table, fieldvaluecomponent.FieldItemID, marks)
		args = append(args, fs.ID, *f.ViaFieldStorageID)
	} else {
		from = fmt.Sprintf("FROM %s v WHERE v.field_id = ? AND v.record_id IN (%s)", table, marks)
		args = append(args, fs.ID)
	}
	for _, id := range some {
		args = append(args, id)
	}
	return from, args
}

// countsOf - entity.ViewFilterFacet.Counts of the filter f on field fs
// among the nodes ids: per value, the nodes having it (through f's
// components field, a node with it in one of its components).
func countsOf(ctx context.Context, client *generated.Client, f entity.ViewFilterDef, fs entity.FieldStorageDef, ids []int) (map[string]int, error) {
	table, column, ok := valueColumn(fs)
	if !ok || fs.FieldType == entity.FieldTypeNumber {
		return nil, fmt.Errorf("a %s field has no options", fs.FieldType)
	}
	node := "v.record_id"
	if f.ViaFieldStorageID != nil {
		node = "c.record_id"
	}
	counts := map[string]int{}
	// A node is in one chunk alone: the chunks' counts add up.
	for some := range slices.Chunk(ids, idsPerQuery) {
		from, args := valuesOf(f, fs, table, some)
		query := fmt.Sprintf("SELECT v.%s, COUNT(DISTINCT %s) %s GROUP BY v.%s", column, node, from, column)
		if err := addCounts(ctx, client, fs.FieldType, database.Rebind(query), args, counts); err != nil {
			return nil, fmt.Errorf("the values field %d has among the nodes found: %w", fs.ID, err)
		}
	}
	return counts, nil
}

// addCounts runs query (a value, its count) and adds its rows to counts,
// the values as a filter takes them: a term's ID, a list option's value,
// "true" or "false".
func addCounts(ctx context.Context, client *generated.Client, ft entity.ContentTypeFieldType, query string, args []any, counts map[string]int) error {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n int
		var value string
		switch ft {
		case entity.FieldTypeBool:
			var b bool
			err = rows.Scan(&b, &n)
			value = strconv.FormatBool(b)
		case entity.FieldTypeTaxonomy:
			var id int64
			err = rows.Scan(&id, &n)
			value = strconv.FormatInt(id, 10)
		default:
			err = rows.Scan(&value, &n)
		}
		if err != nil {
			return err
		}
		counts[value] += n
	}
	return rows.Err()
}

// rangeOf - the smallest and the largest value of the number field fs
// among the nodes ids (through f's components field, of their
// components); false - none of them has one.
func rangeOf(ctx context.Context, client *generated.Client, f entity.ViewFilterDef, fs entity.FieldStorageDef, ids []int) (low, high float64, has bool, err error) {
	if fs.FieldType != entity.FieldTypeNumber {
		return 0, 0, false, fmt.Errorf("a %s field has no range", fs.FieldType)
	}
	table, column, _ := valueColumn(fs)
	for some := range slices.Chunk(ids, idsPerQuery) {
		from, args := valuesOf(f, fs, table, some)
		lo, hi, err := minMax(ctx, client, database.Rebind(fmt.Sprintf("SELECT MIN(v.%s), MAX(v.%s) %s", column, column, from)), args)
		if err != nil {
			return 0, 0, false, fmt.Errorf("the range of field %d among the nodes found: %w", fs.ID, err)
		}
		if !lo.Valid {
			continue
		}
		if !has || lo.Float64 < low {
			low = lo.Float64
		}
		if !has || hi.Float64 > high {
			high = hi.Float64
		}
		has = true
	}
	return low, high, has, nil
}

// minMax runs query (the smallest and the largest value); NULL - no
// value.
func minMax(ctx context.Context, client *generated.Client, query string, args []any) (lo, hi sql.NullFloat64, err error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return lo, hi, err
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		if err := rows.Scan(&lo, &hi); err != nil {
			return lo, hi, err
		}
	}
	return lo, hi, rows.Err()
}
