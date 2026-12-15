package viewquery

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluebool"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluecomponent"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluelist"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluelistmulti"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluetaxonomy"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluetaxonomymulti"
)

// FoundFilterValues implements entity.ViewQuery.FoundFilterValues: per
// filter, the nodes the others find and the values of its field among
// them.
func (e *Engine) FoundFilterValues(ctx context.Context, params entity.ViewRunParams) (map[string][]string, error) {
	client := database.GetClient(ctx, e.client)
	out := map[string][]string{}
	// all - the nodes every filter finds: the others of each one without
	// a value too.
	var all []int
	haveAll := false
	found := func(param string) ([]int, error) {
		if params.QueryParams[param] != "" {
			rest := params
			rest.QueryParams = maps.Clone(params.QueryParams)
			delete(rest.QueryParams, param)
			ids, err := matchingNodeIDs(ctx, client, rest)
			return dedupeInts(ids), err
		}
		if !haveAll {
			ids, err := matchingNodeIDs(ctx, client, params)
			if err != nil {
				return nil, err
			}
			all, haveAll = dedupeInts(ids), true
		}
		return all, nil
	}
	for _, f := range params.Filters {
		if !f.Exposed || !f.FoundOnly || f.FieldStorageID == nil {
			continue
		}
		fs, ok := params.FieldStorages[*f.FieldStorageID]
		if !ok {
			return nil, fmt.Errorf("the values found: missing FieldStorageDef for field_storage_id %d", *f.FieldStorageID)
		}
		ids, err := found(f.ExposedParam)
		if err != nil {
			return nil, err
		}
		if out[f.ExposedParam], err = choicesOf(ctx, client, f, fs, ids); err != nil {
			return nil, err
		}
	}
	for _, f := range params.ModuleFilters {
		if !f.Def.Exposed || !f.Def.FoundOnly || !f.Filter.Choice() {
			continue
		}
		ids, err := found(f.Def.ExposedParam)
		if err != nil {
			return nil, err
		}
		values := []string{}
		if len(ids) > 0 {
			choices, err := f.Filter.Choices(ctx, ids)
			if err != nil {
				return nil, fmt.Errorf("the values found of %s: %w", f.Filter.Key, err)
			}
			values = slices.Compact(slices.Sorted(maps.Values(choices)))
		}
		out[f.Def.ExposedParam] = values
	}
	return out, nil
}

// idsPerQuery - how many node IDs one query of the values found takes: a
// server takes 65535 parameters, and a page without filters finds every
// node of the list.
const idsPerQuery = 10000

// choicesOf - the values the nodes ids have in the filter's field fs (of
// their components, ViaFieldStorageID), each once, as the filter takes them:
// a term's ID, a list option's value, true or false. Never nil.
func choicesOf(ctx context.Context, client *generated.Client, f entity.ViewFilterDef, fs entity.FieldStorageDef, ids []int) ([]string, error) {
	if f.ViaFieldStorageID != nil {
		var items []int
		for some := range slices.Chunk(ids, idsPerQuery) {
			components, err := client.FieldValueComponent.Query().
				Where(fieldvaluecomponent.FieldIDEQ(*f.ViaFieldStorageID), fieldvaluecomponent.RecordIDIn(some...)).
				Select(fieldvaluecomponent.FieldItemID).Ints(ctx)
			if err != nil {
				return nil, fmt.Errorf("the components of field %d of the nodes found: %w", *f.ViaFieldStorageID, err)
			}
			items = append(items, components...)
		}
		ids = items
	}
	values := []string{}
	for some := range slices.Chunk(ids, idsPerQuery) {
		has, err := fieldChoices(ctx, client, fs, some)
		if err != nil {
			return nil, fmt.Errorf("the values field %d has among the nodes found: %w", fs.ID, err)
		}
		values = append(values, has...)
	}
	slices.Sort(values)
	return slices.Compact(values), nil
}

// fieldChoices - the values of the field fs of the nodes ids, as choicesOf
// gives them.
func fieldChoices(ctx context.Context, client *generated.Client, fs entity.FieldStorageDef, ids []int) ([]string, error) {
	switch fs.FieldType {
	case entity.FieldTypeTaxonomy:
		if fs.Multiple() {
			terms, err := client.FieldValueTaxonomyMulti.Query().
				Where(fieldvaluetaxonomymulti.FieldIDEQ(fs.ID), fieldvaluetaxonomymulti.RecordIDIn(ids...)).
				Unique(true).Select(fieldvaluetaxonomymulti.FieldTermID).Ints(ctx)
			return asText(terms, strconv.Itoa), err
		}
		terms, err := client.FieldValueTaxonomy.Query().
			Where(fieldvaluetaxonomy.FieldIDEQ(fs.ID), fieldvaluetaxonomy.RecordIDIn(ids...)).
			Unique(true).Select(fieldvaluetaxonomy.FieldTermID).Ints(ctx)
		return asText(terms, strconv.Itoa), err
	case entity.FieldTypeList:
		if fs.Multiple() {
			return client.FieldValueListMulti.Query().
				Where(fieldvaluelistmulti.FieldIDEQ(fs.ID), fieldvaluelistmulti.RecordIDIn(ids...)).
				Unique(true).Select(fieldvaluelistmulti.FieldValue).Strings(ctx)
		}
		return client.FieldValueList.Query().
			Where(fieldvaluelist.FieldIDEQ(fs.ID), fieldvaluelist.RecordIDIn(ids...)).
			Unique(true).Select(fieldvaluelist.FieldValue).Strings(ctx)
	case entity.FieldTypeBool:
		states, err := client.FieldValueBool.Query().
			Where(fieldvaluebool.FieldIDEQ(fs.ID), fieldvaluebool.RecordIDIn(ids...)).
			Unique(true).Select(fieldvaluebool.FieldValue).Bools(ctx)
		return asText(states, strconv.FormatBool), err
	}
	return nil, fmt.Errorf("a %s field has no options", fs.FieldType)
}

// asText - values in the form text gives them.
func asText[T any](values []T, text func(T) string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = text(v)
	}
	return out
}
