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

// TestRunViewComponentsFilters - filters in a components field's components: the
// films with a component naming the current actor (a reference, contextual),
// with a component whose character contains a text, with no component of a
// character at all; the components themselves never listed.
func TestRunViewComponentsFilters(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		now := time.Now()
		storage := func(name string, ft entity.ContentTypeFieldType, config map[string]any) entity.FieldStorageDef {
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(ft)).SetConfig(config).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return entity.FieldStorageDef{ID: st.ID, MachineName: name, FieldType: ft, Config: config}
		}
		cast := storage("field_cast", entity.FieldTypeComponents, map[string]any{"component_types": []any{"role"}})
		actor := storage("field_actor", entity.FieldTypeReference, map[string]any{})
		character := storage("field_character", entity.FieldTypeText, map[string]any{})

		// Actors 1, 2; films 10 (actor 1 as Stalker, actor 2 as Writer), 11 (actor 2 as Professor), 12 (no cast).
		for id, title := range map[int]string{1: "Actor One", 2: "Actor Two", 10: "Stalker", 11: "Solaris", 12: "Mirror"} {
			seedNode(t, db, id, "film", title, "x/"+title)
		}
		role, err := client.ContentTypeDef.Create().SetMachineName("role").SetLabel("Role").SetEmbedded(true).
			SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		component := func(id, film, delta, actorID int, name string) {
			t.Helper()
			if err := client.FieldRecord.Create().SetID(id).SetComponentParentID(film).SetContentTypeID(role.ID).Exec(ctx); err != nil {
				t.Fatal(err)
			}
			testdb.NodeRecords(t, db)
			if err := client.FieldValueComponent.Create().SetRecordID(film).SetFieldID(cast.ID).SetItemID(id).SetDelta(delta).Exec(ctx); err != nil {
				t.Fatal(err)
			}
			if err := client.FieldValueReference.Create().SetRecordID(id).SetFieldID(actor.ID).SetTargetNodeID(actorID).Exec(ctx); err != nil {
				t.Fatal(err)
			}
			if err := client.FieldValueText.Create().SetRecordID(id).SetFieldID(character.ID).SetValue(name).Exec(ctx); err != nil {
				t.Fatal(err)
			}
		}
		component(100, 10, 0, 1, "Stalker")
		component(101, 10, 1, 2, "Writer")
		component(102, 11, 0, 2, "Professor")

		repo := viewquery.New(client)
		storages := map[int]entity.FieldStorageDef{actor.ID: actor, character.ID: character, cast.ID: cast}
		run := func(f entity.ViewFilterDef, contextNode int) []int {
			t.Helper()
			got, _, err := repo.RunView(ctx, entity.ViewRunParams{Filters: entity.ViewFilterDefs{f}, FieldStorages: storages, ContextNodeID: contextNode, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			var ids []int
			for _, n := range got {
				ids = append(ids, n.ID)
			}
			slices.Sort(ids)
			return ids
		}
		via, actorID, characterID := cast.ID, actor.ID, character.ID
		withActor := entity.ViewFilterDef{FieldStorageID: &actorID, ViaFieldStorageID: &via, Operator: entity.ViewFilterOperatorRelatedToCurrent, Contextual: true}
		if got := run(withActor, 2); !slices.Equal(got, []int{10, 11}) {
			t.Errorf("films with actor 2: %v, want [10 11]", got)
		}
		if got := run(withActor, 1); !slices.Equal(got, []int{10}) {
			t.Errorf("films with actor 1: %v, want [10]", got)
		}
		contains := entity.ViewFilterDef{FieldStorageID: &characterID, ViaFieldStorageID: &via, Operator: entity.ViewFilterOperatorContains, Value: "ess"}
		if got := run(contains, 0); !slices.Equal(got, []int{11}) {
			t.Errorf("a character with \"ess\": %v, want [11]", got)
		}
		empty := entity.ViewFilterDef{FieldStorageID: &characterID, ViaFieldStorageID: &via, Operator: entity.ViewFilterOperatorEmpty}
		if got := run(empty, 0); !slices.Equal(got, []int{1, 2, 12}) {
			t.Errorf("no character: %v, want [1 2 12] (the components never)", got)
		}
	})
}
