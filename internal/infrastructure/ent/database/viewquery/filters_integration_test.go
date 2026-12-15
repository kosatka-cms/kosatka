//go:build dbintegration

package viewquery_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/viewquery"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestRunViewSameAsCurrent - same_as_current keeps the content with a
// value the current item has in the field (any of them, a field with
// several), the current item itself left out; an item without a value,
// or no item, finds nothing.
func TestRunViewSameAsCurrent(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		now := time.Now()
		storage := func(name string, typ entity.ContentTypeFieldType, multiple bool) entity.FieldStorageDef {
			t.Helper()
			config := map[string]any{"multiple": multiple}
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(typ)).SetConfig(config).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return entity.FieldStorageDef{ID: st.ID, MachineName: name, FieldType: typ, Config: config}
		}
		deal, rooms, furnished := storage("field_deal", entity.FieldTypeList, false), storage("field_rooms", entity.FieldTypeList, true),
			storage("field_furnished", entity.FieldTypeBool, false)
		// 1: sale, kitchen, furnished; 2: rent, kitchen + study, not
		// furnished; 3: sale, furnished; 4: nothing.
		for i, v := range []struct {
			deal      string
			rooms     []string
			furnished *bool
		}{{"sale", []string{"kitchen"}, new(true)}, {"rent", []string{"kitchen", "study"}, new(false)}, {"sale", nil, new(true)}, {"", nil, nil}} {
			id := i + 1
			seedNode(t, db, id, "listing", "l", "listing/"+string(rune('a'+i)))
			if v.deal != "" {
				if err := client.FieldValueList.Create().SetRecordID(id).SetFieldID(deal.ID).SetValue(v.deal).Exec(ctx); err != nil {
					t.Fatal(err)
				}
			}
			for _, r := range v.rooms {
				if err := client.FieldValueListMulti.Create().SetRecordID(id).SetFieldID(rooms.ID).SetValue(r).Exec(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if v.furnished != nil {
				if err := client.FieldValueBool.Create().SetRecordID(id).SetFieldID(furnished.ID).SetValue(*v.furnished).Exec(ctx); err != nil {
					t.Fatal(err)
				}
			}
		}
		repo := viewquery.New(client)
		for _, tc := range []struct {
			fs      entity.FieldStorageDef
			current int
			want    []int
		}{
			{deal, 1, []int{3}},
			{deal, 2, nil},
			{rooms, 2, []int{1}},
			{rooms, 1, []int{2}},
			{furnished, 3, []int{1}},
			{deal, 4, nil},
			{deal, 0, nil},
		} {
			id := tc.fs.ID
			nodes, _, err := repo.RunView(ctx, entity.ViewRunParams{
				Filters:       entity.ViewFilterDefs{{FieldStorageID: &id, Operator: entity.ViewFilterOperatorSameAsCurrent, Contextual: true}},
				FieldStorages: map[int]entity.FieldStorageDef{tc.fs.ID: tc.fs},
				ContextNodeID: tc.current, PageSize: 10,
			})
			if err != nil {
				t.Fatal(err)
			}
			var ids []int
			for _, n := range nodes {
				ids = append(ids, n.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Errorf("%s as node %d's: %v, want %v", tc.fs.MachineName, tc.current, ids, tc.want)
			}
		}
	})
}
