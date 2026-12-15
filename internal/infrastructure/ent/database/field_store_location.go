package database

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluelocation"
)

// locationStore - field_value_location, whatever the cardinality: the
// locations ([]entity.Location) in the editor's order (delta); a field
// with one value keeps the first.
var locationStore = &fieldStore{
	table: locationValues,
	read: func(ctx context.Context, c *generated.Client, fields map[int]entity.FieldInstanceDef, nodeIDs []int, sink valueSink) error {
		rows, err := c.FieldValueLocation.Query().Where(fieldvaluelocation.FieldIDIn(slices.Collect(maps.Keys(fields))...), fieldvaluelocation.RecordIDIn(nodeIDs...)).
			Order(generated.Asc(fieldvaluelocation.FieldDelta), generated.Asc(fieldvaluelocation.FieldID)).All(ctx)
		if err != nil {
			return fmt.Errorf("loading location values: %w", err)
		}
		for _, row := range rows {
			sink.add(row.RecordID, row.FieldID, entity.Location{Lat: row.Lat, Lng: row.Lng, Address: row.Address})
		}
		return nil
	},
	write: func(ctx context.Context, c *generated.Client, nodeID int, f entity.FieldInstanceDef, v any, _ int) error {
		if _, err := c.FieldValueLocation.Delete().
			Where(fieldvaluelocation.RecordID(nodeID), fieldvaluelocation.FieldIDEQ(f.FieldStorageID)).Exec(ctx); err != nil {
			return err
		}
		locations := entity.Locations(v)
		if !f.Multiple() && len(locations) > 1 {
			locations = locations[:1]
		}
		for delta, l := range locations {
			if _, err := c.FieldValueLocation.Create().
				SetRecordID(nodeID).SetFieldID(f.FieldStorageID).SetDelta(delta).SetLat(l.Lat).SetLng(l.Lng).SetAddress(l.Address).Save(ctx); err != nil {
				return fmt.Errorf("saving the locations of field %s (node %d): %w", f.MachineName, nodeID, err)
			}
		}
		return nil
	},
}

func init() {
	registerFieldStorage(fieldStorage{single: locationStore}, entity.FieldTypeLocation)
}
