package database

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluecomponent"
)

// componentStore - field_value_component: a components field's items' IDs ([]int)
// in the editor's order (delta); the items' nodes are
// DynamicContentRepository's (saveComponents, loadComponents).
var componentStore = &fieldStore{
	table: componentValues,
	read: func(ctx context.Context, c *generated.Client, fields map[int]entity.FieldInstanceDef, nodeIDs []int, sink valueSink) error {
		rows, err := c.FieldValueComponent.Query().Where(fieldvaluecomponent.FieldIDIn(slices.Collect(maps.Keys(fields))...), fieldvaluecomponent.RecordIDIn(nodeIDs...)).
			Order(generated.Asc(fieldvaluecomponent.FieldDelta), generated.Asc(fieldvaluecomponent.FieldID)).All(ctx)
		if err != nil {
			return fmt.Errorf("loading component values: %w", err)
		}
		for _, row := range rows {
			sink.add(row.RecordID, row.FieldID, row.ItemID)
		}
		return nil
	},
	write: func(ctx context.Context, c *generated.Client, nodeID int, f entity.FieldInstanceDef, v any, _ int) error {
		if _, err := c.FieldValueComponent.Delete().
			Where(fieldvaluecomponent.RecordID(nodeID), fieldvaluecomponent.FieldIDEQ(f.FieldStorageID)).Exec(ctx); err != nil {
			return err
		}
		for delta, itemID := range entity.ComponentIDs(v) {
			if _, err := c.FieldValueComponent.Create().
				SetRecordID(nodeID).SetFieldID(f.FieldStorageID).SetItemID(itemID).SetDelta(delta).Save(ctx); err != nil {
				return fmt.Errorf("saving the component %d of node %d: %w", itemID, nodeID, err)
			}
		}
		return nil
	},
}

func init() {
	registerFieldStorage(fieldStorage{single: componentStore}, entity.FieldTypeComponents)
}
