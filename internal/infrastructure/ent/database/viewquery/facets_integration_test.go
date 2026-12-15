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

// TestFilterFacets - the counts of the filters offering only what is found
// or counting their options: per value, the items the other filters find
// with it, its own value left out; of a field with several values, of a
// yes or no, of a field in the items' components (an item once, whatever
// number of its components have the value) and of a module's choice too.
// The filters that aren't so are left out, and what the list never shows
// (an unpublished item by the status filter, another author's by the
// context) counts nothing.
func TestFilterFacets(t *testing.T) {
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
		// The rooms of flats 1 (two, on one floor) and 3 are on these floors.
		room, err := client.ContentTypeDef.Create().SetMachineName("room").SetLabel("Room").SetEmbedded(true).
			SetCreatedBy(1).SetCreatedAt(time.Now()).SetUpdatedAt(time.Now()).Save(ctx)
		check(err)
		for _, of := range []struct {
			id, flat, delta int
			floor           string
		}{{100, 1, 0, "low"}, {101, 3, 0, "high"}, {102, 1, 1, "low"}} {
			check(client.FieldRecord.Create().SetID(of.id).SetComponentParentID(of.flat).SetContentTypeID(room.ID).Exec(ctx))
			testdb.NodeRecords(t, db)
			check(client.FieldValueComponent.Create().SetRecordID(of.flat).SetFieldID(parts).SetItemID(of.id).SetDelta(of.delta).Exec(ctx))
			check(client.FieldValueList.Create().SetRecordID(of.id).SetFieldID(floor).SetValue(of.floor).Exec(ctx))
		}

		// The filters offering only what is found; extras counts its
		// options instead, the district neither.
		exposed := func(field int, op entity.ViewFilterOperator, param string, foundOnly bool) entity.ViewFilterDef {
			return entity.ViewFilterDef{FieldStorageID: &field, Operator: op, Exposed: true, ExposedParam: param, FoundOnly: foundOnly}
		}
		counted := exposed(extras, entity.ViewFilterOperatorIn, "extras", false)
		counted.OptionCounts = true
		inComponents := exposed(floor, entity.ViewFilterOperatorEq, "floor", true)
		inComponents.ViaFieldStorageID = &parts
		filters := entity.ViewFilterDefs{
			{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"},
			{BuiltinField: entity.ViewFilterBuiltinContentType, Operator: entity.ViewFilterOperatorEq, Value: "flat"},
			exposed(district, entity.ViewFilterOperatorEq, "district", false),
			exposed(street, entity.ViewFilterOperatorEq, "street", true),
			exposed(rooms, entity.ViewFilterOperatorIn, "rooms", true),
			counted,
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
		id := func(name string) string { return strconv.Itoa(terms[name]) }
		none := map[string]int{}
		repo := viewquery.New(client)
		for _, tc := range []struct {
			name   string
			query  map[string]string
			author int
			want   map[string]map[string]int
		}{
			{"nothing chosen: what the published ones have", nil, 0, map[string]map[string]int{
				"street": {id("lake"): 1, id("mill"): 1, id("pine"): 1}, "rooms": {"1": 1, "2": 2}, "extras": {"balcony": 2, "loggia": 1},
				"near": {id("lake"): 1, id("mill"): 1, id("pine"): 1}, "lift": {"true": 2, "false": 1}, "floor": {"low": 1, "high": 1},
				"state": {"new": 2, "sold": 1},
			}},
			{"a district: its streets and the rest", map[string]string{"district": id("center")}, 0, map[string]map[string]int{
				"street": {id("lake"): 1, id("mill"): 1}, "rooms": {"1": 1, "2": 1}, "extras": {"balcony": 2, "loggia": 1},
				"near": {id("lake"): 1, id("mill"): 1, id("pine"): 1}, "lift": {"true": 2}, "floor": {"low": 1}, "state": {"new": 1, "sold": 1},
			}},
			{"a street too: the other streets still offered", map[string]string{"district": id("center"), "street": id("lake")}, 0, map[string]map[string]int{
				"street": {id("lake"): 1, id("mill"): 1}, "rooms": {"1": 1}, "extras": {"balcony": 1}, "near": {id("mill"): 1, id("pine"): 1},
				"lift": {"true": 1}, "floor": {"low": 1}, "state": {"new": 1},
			}},
			{"a street of another district: nothing but the streets of the one chosen", map[string]string{"district": id("north"), "street": id("mill")}, 0, map[string]map[string]int{
				"street": {id("pine"): 1}, "rooms": none, "extras": none, "near": none, "lift": none, "floor": none, "state": none,
			}},
			{"several extras: each counted without them", map[string]string{"extras": "loggia,balcony"}, 0, map[string]map[string]int{
				"street": {id("lake"): 1, id("mill"): 1}, "rooms": {"1": 1, "2": 1}, "extras": {"balcony": 2, "loggia": 1},
				"near": {id("lake"): 1, id("mill"): 1, id("pine"): 1}, "lift": {"true": 2}, "floor": {"low": 1}, "state": {"new": 1, "sold": 1},
			}},
			{"by a module's choice", map[string]string{"state": "sold"}, 0, map[string]map[string]int{
				"street": {id("mill"): 1}, "rooms": {"2": 1}, "extras": {"balcony": 1, "loggia": 1}, "near": {id("lake"): 1}, "lift": {"true": 1},
				"floor": none, "state": {"new": 2, "sold": 1},
			}},
			{"of the page's author", nil, 2, map[string]map[string]int{
				"street": {id("mill"): 1}, "rooms": {"2": 1}, "extras": {"balcony": 1, "loggia": 1}, "near": {id("lake"): 1}, "lift": {"true": 1},
				"floor": none, "state": {"sold": 1},
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				params := entity.ViewRunParams{Filters: filters, ModuleFilters: module, FieldStorages: storages, QueryParams: tc.query, ContextCreatedByID: tc.author}
				if tc.author > 0 {
					params.Filters = append(slices.Clone(filters), entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinCreatedBy, Operator: entity.ViewFilterOperatorEq, Contextual: true})
				}
				before := maps.Clone(tc.query)
				got, err := repo.FilterFacets(ctx, params)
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
					if facet, ok := got[param]; !ok || facet.Counts == nil || !maps.Equal(facet.Counts, want) || facet.HasRange {
						t.Errorf("%s: %+v, want %v", param, facet, want)
					}
				}
			})
		}
	})
}

// TestFilterFacetsOfDates - a View listing an item at each of its dates
// counts the items with a date the filters on it pass, each once.
func TestFilterFacetsOfDates(t *testing.T) {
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
		for since, want := range map[string]map[string]int{"": {"big": 1, "small": 1}, "2031-05-04": {"big": 1}, "2031-06-01": {}} {
			params.QueryParams = map[string]string{"since": since}
			got, err := viewquery.New(client).FilterFacets(ctx, params)
			if err != nil {
				t.Fatal(err)
			}
			if counts := got["hall"].Counts; !maps.Equal(counts, want) {
				t.Errorf("since %q: %v, want %v", since, counts, want)
			}
		}
	})
}

// TestFilterFacetRange - a number filter showing its range has the
// smallest and the largest value of its field among the items the filters
// on other fields find: those on its own field (both ends of a "from-to"
// pair) left out, an unpublished item never; of a field in the items'
// components, of the components of those items. None with a value - no
// range.
func TestFilterFacetRange(t *testing.T) {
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
		maker := storage("maker", entity.FieldTypeList, map[string]any{})
		price := storage("price", entity.FieldTypeNumber, map[string]any{})
		variants := storage("variants", entity.FieldTypeComponents, map[string]any{"component_types": []any{"variant"}})
		variantPrice := storage("variant_price", entity.FieldTypeNumber, map[string]any{})
		variant, err := client.ContentTypeDef.Create().SetMachineName("variant").SetLabel("Variant").SetEmbedded(true).
			SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		for _, it := range []struct {
			id       int
			maker    string
			price    float64
			variants []float64
		}{{1, "acme", 100, []float64{90, 120.5}}, {2, "acme", 250, nil}, {3, "birch", 80, []float64{60}}, {4, "acme", 999, []float64{5}}} {
			seedNode(t, db, it.id, "chair", "chair "+strconv.Itoa(it.id), "chair/"+strconv.Itoa(it.id))
			check(client.FieldValueList.Create().SetRecordID(it.id).SetFieldID(maker).SetValue(it.maker).Exec(ctx))
			check(client.FieldValueNumber.Create().SetRecordID(it.id).SetFieldID(price).SetValue(it.price).Exec(ctx))
			for i, p := range it.variants {
				rec := it.id*100 + i
				check(client.FieldRecord.Create().SetID(rec).SetComponentParentID(it.id).SetContentTypeID(variant.ID).Exec(ctx))
				testdb.NodeRecords(t, db)
				check(client.FieldValueComponent.Create().SetRecordID(it.id).SetFieldID(variants).SetItemID(rec).SetDelta(i).Exec(ctx))
				check(client.FieldValueNumber.Create().SetRecordID(rec).SetFieldID(variantPrice).SetValue(p).Exec(ctx))
			}
		}
		_, err = db.DB.Exec(db.Dialect.Rebind(`UPDATE nodes SET status = 0 WHERE id = ?`), 4)
		check(err)

		ranged := func(field int, op entity.ViewFilterOperator, param string) entity.ViewFilterDef {
			return entity.ViewFilterDef{FieldStorageID: &field, Operator: op, Exposed: true, ExposedParam: param, ShowRange: true}
		}
		inVariants := ranged(variantPrice, entity.ViewFilterOperatorGte, "vfrom")
		inVariants.ViaFieldStorageID = &variants
		filters := entity.ViewFilterDefs{
			{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"},
			{FieldStorageID: &maker, Operator: entity.ViewFilterOperatorEq, Exposed: true, ExposedParam: "maker"},
			ranged(price, entity.ViewFilterOperatorGte, "from"),
			ranged(price, entity.ViewFilterOperatorLte, "to"),
			inVariants,
		}
		type span struct{ min, max float64 }
		repo := viewquery.New(client)
		for _, tc := range []struct {
			name  string
			query map[string]string
			want  map[string]*span
		}{
			{"nothing chosen", nil, map[string]*span{"from": {80, 250}, "to": {80, 250}, "vfrom": {60, 120.5}}},
			{"a maker", map[string]string{"maker": "acme"}, map[string]*span{"from": {100, 250}, "to": {100, 250}, "vfrom": {90, 120.5}}},
			{"the field's own ends left out", map[string]string{"from": "200", "to": "300"}, map[string]*span{"from": {80, 250}, "to": {80, 250}, "vfrom": nil}},
			{"none found", map[string]string{"maker": "birch", "vfrom": "100"}, map[string]*span{"from": nil, "to": nil, "vfrom": {60, 60}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := repo.FilterFacets(ctx, entity.ViewRunParams{Filters: filters, FieldStorages: storages, QueryParams: tc.query})
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != len(tc.want) {
					t.Errorf("filters: %v", slices.Sorted(maps.Keys(got)))
				}
				for param, want := range tc.want {
					facet := got[param]
					switch {
					case facet.Counts != nil:
						t.Errorf("%s: counted %v", param, facet.Counts)
					case want == nil && facet.HasRange:
						t.Errorf("%s: %v - %v, want none", param, facet.Min, facet.Max)
					case want != nil && (!facet.HasRange || facet.Min != want.min || facet.Max != want.max):
						t.Errorf("%s: %+v, want %v - %v", param, facet, want.min, want.max)
					}
				}
			})
		}
	})
}
