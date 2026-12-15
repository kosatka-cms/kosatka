package database

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldrecord"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluecomponent"
)

// A component is a field record of its own (FieldRecord): standing in
// its content item's record (component_parent_id - of the item's node's
// number), its field set named (content_type_id), its values of its
// number; field_value_component has its place in the item's field. It
// goes with the item - its record's cascade.

// componentSet - a field set as its items are read and saved: the type and
// its fields.
type componentSet struct {
	def    entity.ContentTypeDef
	fields entity.FieldInstanceDefs
}

// componentTypes - the field set (its machine name) of each of ids that
// is a component's record; another is left out.
func componentTypes(ctx context.Context, client *generated.Client, ids []int) (map[int]string, error) {
	rows, err := client.FieldRecord.Query().
		Where(fieldrecord.IDIn(ids...), fieldrecord.ComponentParentIDNotNil()).
		Select(fieldrecord.FieldID, fieldrecord.FieldContentTypeID).
		WithContentType(func(q *generated.ContentTypeDefQuery) {
			q.Select(contenttypedef.FieldID, contenttypedef.FieldMachineName)
		}).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int]string, len(rows))
	for _, row := range rows {
		if set := row.Edges.ContentType; set != nil {
			out[row.ID] = set.MachineName
		}
	}
	return out, nil
}

// componentSets - the field sets named, read once per call; a name that
// isn't a field set is left out.
func (r DynamicContentRepository) componentSets(ctx context.Context, names []string) (map[string]componentSet, error) {
	out := map[string]componentSet{}
	for _, name := range names {
		if _, done := out[name]; done {
			continue
		}
		def, err := r.types.ContentTypeByMachineName(ctx, name)
		if generated.IsNotFound(err) || errors.Is(err, entity.ErrEntityNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("loading the field set %q: %w", name, err)
		}
		if !def.Embedded {
			continue
		}
		fields, err := r.types.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			return nil, fmt.Errorf("loading the fields of the field set %q: %w", name, err)
		}
		out[name] = componentSet{def: *def, fields: fields.SortBySortOrder()}
	}
	return out, nil
}

// loadComponents puts in values, for each components field, its items (the
// item IDs read) with their content: their set's fields, their values
// and text formats - read for all the items of a set at once. An item
// whose set is gone is left out.
func (r DynamicContentRepository) loadComponents(ctx context.Context, client *generated.Client, values map[int]any) error {
	return r.loadComponentsOf(ctx, client, map[int]map[int]any{0: values})
}

// loadComponentsOf - loadComponents for the values of several nodes (by
// node ID): every node's items read together, a query for the items'
// sets and two per set.
func (r DynamicContentRepository) loadComponentsOf(ctx context.Context, client *generated.Client, valuesByNode map[int]map[int]any) error {
	var ids []int
	for _, values := range valuesByNode {
		for _, f := range r.fields {
			if f.FieldType == entity.FieldTypeComponents {
				ids = append(ids, entity.ComponentIDs(values[f.ID])...)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	typeOf, err := componentTypes(ctx, client, ids)
	if err != nil {
		return fmt.Errorf("loading the components: %w", err)
	}
	sets, err := r.componentSets(ctx, slices.Collect(maps.Values(typeOf)))
	if err != nil {
		return err
	}
	bySet := map[string][]int{}
	for _, id := range ids {
		if name, ok := typeOf[id]; ok {
			bySet[name] = append(bySet[name], id)
		}
	}
	setValues := map[int]map[int]any{}
	setFormats := map[int]map[int]int{}
	for name, setIDs := range bySet {
		set, ok := sets[name]
		if !ok {
			continue
		}
		vals, err := ContentTypeRepository{client: r.client}.fieldValues(ctx, setIDs, set.fields, true)
		if err != nil {
			return fmt.Errorf("loading the values of the components of %s: %w", name, err)
		}
		formats, err := textFormatIDsForNodes(ctx, client, setIDs, set.fields)
		if err != nil {
			return fmt.Errorf("loading the text formats of the components of %s: %w", name, err)
		}
		maps.Copy(setValues, vals)
		maps.Copy(setFormats, formats)
	}
	for _, values := range valuesByNode {
		for _, f := range r.fields {
			if f.FieldType != entity.FieldTypeComponents {
				continue
			}
			fieldIDs := entity.ComponentIDs(values[f.ID])
			if len(fieldIDs) == 0 {
				continue
			}
			items := make([]entity.Component, 0, len(fieldIDs))
			for _, id := range fieldIDs {
				set, ok := sets[typeOf[id]]
				if !ok {
					continue
				}
				formats := setFormats[id]
				if formats == nil {
					formats = map[int]int{}
				}
				items = append(items, entity.Component{ID: id, Type: set.def.MachineName, Fields: set.fields, Values: setValues[id], TextFormats: formats})
			}
			values[f.ID] = items
		}
	}
	return nil
}

// saveComponents saves the items of the components fields in values with
// their node parent (its ID set): an item of the field's own (its ID and
// set those of one of the parent's items of that field) updated, any
// other created, the field's items left out deleted; a new item of a set
// the field doesn't take (any more) is dropped - an own one is kept. The
// values returned have each components field's item IDs in order
// (SetFieldValues writes them). An item's values are its set's fields' -
// by their instance IDs, or its Snapshot's (a reverted revision).
func (r DynamicContentRepository) saveComponents(ctx context.Context, client *generated.Client, parent entity.Node, values map[int]any) (map[int]any, error) {
	out := values
	cloned := false
	for _, f := range r.fields {
		if f.FieldType != entity.FieldTypeComponents {
			continue
		}
		if !cloned {
			out, cloned = maps.Clone(values), true
			if out == nil {
				out = map[int]any{}
			}
		}
		own, err := client.FieldValueComponent.Query().
			Where(fieldvaluecomponent.RecordID(parent.ID), fieldvaluecomponent.FieldIDEQ(f.FieldStorageID)).
			Select(fieldvaluecomponent.FieldItemID).Ints(ctx)
		if err != nil {
			return nil, fmt.Errorf("loading the components of field %s (node %d): %w", f.MachineName, parent.ID, err)
		}
		ownTypes := map[int]string{}
		if len(own) > 0 {
			if ownTypes, err = componentTypes(ctx, client, own); err != nil {
				return nil, fmt.Errorf("loading the components of field %s (node %d): %w", f.MachineName, parent.ID, err)
			}
		}
		sets, err := r.componentSets(ctx, append(f.ComponentTypes(), slices.Collect(maps.Values(ownTypes))...))
		if err != nil {
			return nil, err
		}
		var ids []int
		for _, item := range entity.Components(values[f.ID]) {
			isOwn := item.ID > 0 && ownTypes[item.ID] == item.Type
			set, ok := sets[item.Type]
			if !ok || (!isOwn && !slices.Contains(f.ComponentTypes(), item.Type)) {
				continue
			}
			id, err := r.saveComponent(ctx, client, parent, set, item, isOwn)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		var stale []int
		for _, id := range own {
			if !slices.Contains(ids, id) {
				stale = append(stale, id)
			}
		}
		if len(stale) > 0 {
			// Their values, their row in the field go with them (cascade).
			if _, err := client.FieldRecord.Delete().Where(fieldrecord.IDIn(stale...), fieldrecord.ComponentParentID(parent.ID)).Exec(ctx); err != nil {
				return nil, fmt.Errorf("deleting the components %v of node %d: %w", stale, parent.ID, err)
			}
		}
		out[f.ID] = ids
	}
	return out, nil
}

// saveComponent saves item of set with parent: its record created
// unless own (one of the parent's), standing in the parent's - of the
// parent node's number - then its values; its ID. A component's words
// aren't the search's: it has no page of its own.
func (r DynamicContentRepository) saveComponent(ctx context.Context, client *generated.Client, parent entity.Node, set componentSet, item entity.Component, own bool) (int, error) {
	values, formats := item.Values, item.TextFormats
	if item.Snapshot != nil {
		values, formats = item.Snapshot.Values(set.fields)
	}
	id := item.ID
	if !own {
		rec, err := client.FieldRecord.Create().
			SetComponentParentID(parent.ID).
			SetContentTypeID(set.def.ID).
			Save(ctx)
		if err != nil {
			return 0, fmt.Errorf("creating a component of %s (node %d): %w", set.def.MachineName, parent.ID, err)
		}
		id = rec.ID
	}
	if _, err := writeFieldValues(ctx, client, id, set.fields, values, formats); err != nil {
		return 0, fmt.Errorf("saving the values of component %d: %w", id, err)
	}
	return id, nil
}
