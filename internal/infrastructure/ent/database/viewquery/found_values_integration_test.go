//go:build dbintegration

package viewquery_test

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/viewquery"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestFoundFilterValues - the values offered by the filters offering only
// what is found: those of the items the other filters find, its own value
// left out; of a field with several values, of a yes or no, of a field in
// the items' components and of a module's choice too. The filters that aren't
// so are left out, and what the list never shows (an unpublished item by
// the status filter, another author's by the context) offers nothing.
func TestFoundFilterValues(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		now := time.Now()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		storages := map[int]entity.FieldStorageDef{}
		storage := func(name string, ft entity.ContentTypeFieldType, config map[string]any) int {
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(ft)).SetConfig(config).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			storages[st.ID] = entity.FieldStorageDef{ID: st.ID, MachineName: name, FieldType: ft, Config: config}
			return st.ID
		}
		voc, err := client.TaxonomyVocabulary.Create().SetName("Places").SetSlug("places").Save(ctx)
		check(err)
		terms := map[string]int{}
		for _, name := range []string{"center", "north", "lake", "mill", "pine"} {
			term, err := client.TaxonomyTermData.Create().SetVid(voc.ID).SetName(name).SetSlug(name).Save(ctx)
			check(err)
			terms[name] = term.ID
		}
		district := storage("district", entity.FieldTypeTaxonomy, map[string]any{})
		street := storage("street", entity.FieldTypeTaxonomy, map[string]any{})
		near := storage("near", entity.FieldTypeTaxonomy, map[string]any{"multiple": true})
		rooms := storage("rooms", entity.FieldTypeList, map[string]any{})
		extras := storage("extras", entity.FieldTypeList, map[string]any{"multiple": true})
		lift := storage("lift", entity.FieldTypeBool, map[string]any{})
		parts := storage("parts", entity.FieldTypeComponents, map[string]any{"component_types": []any{"room"}})
		floor := storage("floor", entity.FieldTypeList, map[string]any{})

		flat := func(id int, title, districtName, streetName, roomCount string, extra []string, hasLift bool, nearTo ...string) {
			t.Helper()
			seedNode(t, db, id, "flat", title, "flat/"+title)
			check(client.FieldValueTaxonomy.Create().SetRecordID(id).SetFieldID(district).SetTermID(terms[districtName]).Exec(ctx))
			check(client.FieldValueTaxonomy.Create().SetRecordID(id).SetFieldID(street).SetTermID(terms[streetName]).Exec(ctx))
			check(client.FieldValueList.Create().SetRecordID(id).SetFieldID(rooms).SetValue(roomCount).Exec(ctx))
			for _, e := range extra {
				check(client.FieldValueListMulti.Create().SetRecordID(id).SetFieldID(extras).SetValue(e).Exec(ctx))
			}
			check(client.FieldValueBool.Create().SetRecordID(id).SetFieldID(lift).SetValue(hasLift).Exec(ctx))
			for _, name := range nearTo {
				check(client.FieldValueTaxonomyMulti.Create().SetRecordID(id).SetFieldID(near).SetTermID(terms[name]).Exec(ctx))
			}
		}
		flat(1, "one", "center", "lake", "1", []string{"balcony"}, true, "mill", "pine")
		flat(2, "two", "center", "mill", "2", []string{"balcony", "loggia"}, true, "lake")
		flat(3, "three", "north", "pine", "2", nil, false)
		// Unpublished, on a street and of a size no other has.
		flat(4, "draft", "north", "lake", "5", nil, false)
		_, err = db.DB.Exec(db.Dialect.Rebind(`UPDATE nodes SET status = 0 WHERE id = ?`), 4)
		check(err)
		// Flat 2 is bob's.
		_, err = db.DB.Exec(`INSERT INTO users (id, username, slug, password_hash) VALUES (2, 'bob', 'bob', '')`)
		check(err)
		_, err = db.DB.Exec(db.Dialect.Rebind(`UPDATE nodes SET created_by = 2 WHERE id = ?`), 2)
		check(err)
		// The rooms of flats 1 and 3 are on these floors.
		room, err := client.ContentTypeDef.Create().SetMachineName("room").SetLabel("Room").SetEmbedded(true).
			SetCreatedBy(1).SetCreatedAt(time.Now()).SetUpdatedAt(time.Now()).Save(ctx)
		check(err)
		for id, of := range map[int]struct {
			flat  int
			floor string
		}{100: {1, "low"}, 101: {3, "high"}} {
			check(client.FieldRecord.Create().SetID(id).SetComponentParentID(of.flat).SetContentTypeID(room.ID).Exec(ctx))
			testdb.NodeRecords(t, db)
			check(client.FieldValueComponent.Create().SetRecordID(of.flat).SetFieldID(parts).SetItemID(id).SetDelta(0).Exec(ctx))
			check(client.FieldValueList.Create().SetRecordID(id).SetFieldID(floor).SetValue(of.floor).Exec(ctx))
		}

		exposed := func(field int, op entity.ViewFilterOperator, param string, foundOnly bool) entity.ViewFilterDef {
			return entity.ViewFilterDef{FieldStorageID: &field, Operator: op, Exposed: true, ExposedParam: param, FoundOnly: foundOnly}
		}
		inComponents := exposed(floor, entity.ViewFilterOperatorEq, "floor", true)
		inComponents.ViaFieldStorageID = &parts
		filters := entity.ViewFilterDefs{
			{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"},
			{BuiltinField: entity.ViewFilterBuiltinContentType, Operator: entity.ViewFilterOperatorEq, Value: "flat"},
			exposed(district, entity.ViewFilterOperatorEq, "district", false),
			exposed(street, entity.ViewFilterOperatorEq, "street", true),
			exposed(rooms, entity.ViewFilterOperatorIn, "rooms", true),
			exposed(extras, entity.ViewFilterOperatorIn, "extras", true),
			exposed(near, entity.ViewFilterOperatorIn, "near", true),
			exposed(lift, entity.ViewFilterOperatorEq, "lift", true),
			inComponents,
		}
		state := entity.ViewModuleFilter{Module: "flow", Key: "flow.state",
			Options: func(context.Context) ([]entity.ViewModuleOption, error) { return nil, nil },
			Choices: func(_ context.Context, ids []int) (map[int]string, error) {
				out := map[int]string{}
				for id, v := range map[int]string{1: "new", 2: "sold", 3: "new"} {
					if slices.Contains(ids, id) {
						out[id] = v
					}
				}
				return out, nil
			}}
		module := []entity.ViewRunModuleFilter{{Filter: state,
			Def: entity.ViewFilterDef{BuiltinField: "flow.state", Operator: entity.ViewFilterOperatorEq, Exposed: true, ExposedParam: "state", FoundOnly: true}}}
		term := func(names ...string) []string {
			out := make([]string, len(names))
			for i, n := range names {
				out[i] = strconv.Itoa(terms[n])
			}
			return out
		}
		repo := viewquery.New(client)
		for _, tc := range []struct {
			name   string
			query  map[string]string
			author int
			want   map[string][]string
		}{
			{"nothing chosen: what the published ones have", nil, 0, map[string][]string{
				"street": term("lake", "mill", "pine"), "rooms": {"1", "2"}, "extras": {"balcony", "loggia"}, "near": term("lake", "mill", "pine"),
				"lift": {"true", "false"}, "floor": {"low", "high"}, "state": {"new", "sold"},
			}},
			{"a district: its streets and the rest", map[string]string{"district": term("center")[0]}, 0, map[string][]string{
				"street": term("lake", "mill"), "rooms": {"1", "2"}, "extras": {"balcony", "loggia"}, "near": term("lake", "mill", "pine"),
				"lift": {"true"}, "floor": {"low"}, "state": {"new", "sold"},
			}},
			{"a street too: the other streets still offered", map[string]string{"district": term("center")[0], "street": term("lake")[0]}, 0, map[string][]string{
				"street": term("lake", "mill"), "rooms": {"1"}, "extras": {"balcony"}, "near": term("mill", "pine"),
				"lift": {"true"}, "floor": {"low"}, "state": {"new"},
			}},
			{"a street of another district: nothing but the streets of the one chosen", map[string]string{"district": term("north")[0], "street": term("mill")[0]}, 0, map[string][]string{
				"street": term("pine"), "rooms": {}, "extras": {}, "near": {}, "lift": {}, "floor": {}, "state": {},
			}},
			{"by a module's choice", map[string]string{"state": "sold"}, 0, map[string][]string{
				"street": term("mill"), "rooms": {"2"}, "extras": {"balcony", "loggia"}, "near": term("lake"), "lift": {"true"}, "floor": {}, "state": {"new", "sold"},
			}},
			{"of the page's author", nil, 2, map[string][]string{
				"street": term("mill"), "rooms": {"2"}, "extras": {"balcony", "loggia"}, "near": term("lake"), "lift": {"true"}, "floor": {}, "state": {"sold"},
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				params := entity.ViewRunParams{Filters: filters, ModuleFilters: module, FieldStorages: storages, QueryParams: tc.query, ContextCreatedByID: tc.author}
				if tc.author > 0 {
					params.Filters = append(slices.Clone(filters), entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinCreatedBy, Operator: entity.ViewFilterOperatorEq, Contextual: true})
				}
				before := maps.Clone(tc.query)
				got, err := repo.FoundFilterValues(ctx, params)
				if err != nil {
					t.Fatal(err)
				}
				if !maps.Equal(tc.query, before) {
					t.Errorf("the query was changed: %v, was %v", tc.query, before)
				}
				if len(got) != len(tc.want) {
					t.Errorf("filters: %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(tc.want)))
				}
				for param, want := range tc.want {
					if values := got[param]; values == nil || !slices.Equal(slices.Sorted(slices.Values(values)), slices.Sorted(slices.Values(want))) {
						t.Errorf("%s: %v, want %v", param, values, want)
					}
				}
			})
		}
	})
}

// TestFoundFilterValuesOfDates - a View listing an item at each of its
// dates offers the values of the items with a date the filters on it pass.
func TestFoundFilterValuesOfDates(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		now := time.Now()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		storages := map[int]entity.FieldStorageDef{}
		storage := func(name string, ft entity.ContentTypeFieldType, config map[string]any) entity.FieldStorageDef {
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(ft)).SetConfig(config).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			storages[st.ID] = entity.FieldStorageDef{ID: st.ID, MachineName: name, FieldType: ft, Config: config}
			return storages[st.ID]
		}
		shows := storage("shows", entity.FieldTypeDate, map[string]any{"multiple": true})
		hall := storage("hall", entity.FieldTypeList, map[string]any{})
		for id, of := range map[int]struct {
			hall string
			days []int
		}{1: {"big", []int{2, 9}}, 2: {"small", []int{3}}} {
			seedNode(t, db, id, "play", of.hall, "play/"+of.hall)
			check(client.FieldValueList.Create().SetRecordID(id).SetFieldID(hall.ID).SetValue(of.hall).Exec(ctx))
			for i, d := range of.days {
				check(client.FieldValueDate.Create().SetRecordID(id).SetFieldID(shows.ID).SetValue(time.Date(2031, 5, d, 0, 0, 0, 0, time.UTC)).SetDelta(i).Exec(ctx))
			}
		}
		params := entity.ViewRunParams{FieldStorages: storages, EachDate: &shows, Filters: entity.ViewFilterDefs{
			{FieldStorageID: &shows.ID, Operator: entity.ViewFilterOperatorGte, Exposed: true, ExposedParam: "since"},
			{FieldStorageID: &hall.ID, Operator: entity.ViewFilterOperatorEq, Exposed: true, ExposedParam: "hall", FoundOnly: true},
		}}
		for since, want := range map[string][]string{"": {"big", "small"}, "2031-05-04": {"big"}, "2031-06-01": {}} {
			params.QueryParams = map[string]string{"since": since}
			got, err := viewquery.New(client).FoundFilterValues(ctx, params)
			if err != nil {
				t.Fatal(err)
			}
			if values := slices.Sorted(slices.Values(got["hall"])); !slices.Equal(values, want) {
				t.Errorf("since %q: %v, want %v", since, values, want)
			}
		}
	})
}
