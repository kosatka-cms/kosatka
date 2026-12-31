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

// TestSliderBlankRule - the ends of a slider (a "from" and a "to" filter of
// one number field, both with ShowSlider): a limit set drops the items
// without a value, unless the visitor keeps them with the pair's checkbox;
// a side with no parameter limits nothing, so an item without a value stays
// while neither side is set. Items beyond a limit go whatever the checkbox
// says.
func TestSliderBlankRule(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		now := time.Now()
		st, err := client.FieldStorageDef.Create().SetMachineName("rating").SetFieldType(string(entity.FieldTypeNumber)).SetConfig(map[string]any{}).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		field := st.ID
		storages := map[int]entity.FieldStorageDef{field: {ID: field, MachineName: "rating", FieldType: entity.FieldTypeNumber, Config: map[string]any{}}}
		// 1: 3.5, 2: 6.3, 3: 9, 4: none.
		for id, v := range map[int]*float64{1: ptr(3.5), 2: ptr(6.3), 3: ptr(9), 4: nil} {
			seedNode(t, db, id, "film", "film", "film/"+string(rune('0'+id)))
			if v != nil {
				if err := client.FieldValueNumber.Create().SetRecordID(id).SetFieldID(field).SetValue(*v).Exec(ctx); err != nil {
					t.Fatal(err)
				}
			}
		}
		end := func(op entity.ViewFilterOperator, param string) entity.ViewFilterDef {
			return entity.ViewFilterDef{FieldStorageID: &field, Operator: op, Exposed: true, ExposedParam: param, ShowSlider: true}
		}
		filters := entity.ViewFilterDefs{end(entity.ViewFilterOperatorGte, "from"), end(entity.ViewFilterOperatorLte, "to")}
		if got := filters.BlankParam(filters[1]); got != "from_blank" {
			t.Fatalf("the pair's checkbox parameter: %q", got)
		}
		repo := viewquery.New(client)
		for _, tc := range []struct {
			name  string
			query map[string]string
			want  []int
		}{
			{"no limit", nil, []int{1, 2, 3, 4}},
			{"no limit, the checkbox alone", map[string]string{"from_blank": "1"}, []int{1, 2, 3, 4}},
			{"a lower limit", map[string]string{"from": "6"}, []int{2, 3}},
			{"a lower limit, kept the unrated", map[string]string{"from": "6", "from_blank": "1"}, []int{2, 3, 4}},
			{"an upper limit", map[string]string{"to": "6.3"}, []int{1, 2}},
			{"an upper limit, kept the unrated", map[string]string{"to": "6.3", "from_blank": "1"}, []int{1, 2, 4}},
			{"both limits", map[string]string{"from": "4", "to": "7"}, []int{2}},
			{"both limits, kept the unrated", map[string]string{"from": "4", "to": "7", "from_blank": "1"}, []int{2, 4}},
			{"a limit nothing meets", map[string]string{"from": "9.5", "from_blank": "1"}, []int{4}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				nodes, _, err := repo.RunView(ctx, entity.ViewRunParams{Filters: filters, FieldStorages: storages, QueryParams: tc.query, PageSize: 20})
				if err != nil {
					t.Fatal(err)
				}
				var ids []int
				for _, n := range nodes {
					ids = append(ids, n.ID)
				}
				slices.Sort(ids)
				if !slices.Equal(ids, tc.want) {
					t.Errorf("found %v, want %v", ids, tc.want)
				}
			})
		}
		// The scale is the range of the field among what the other filters find.
		facets, err := repo.FilterFacets(ctx, entity.ViewRunParams{Filters: filters, FieldStorages: storages, QueryParams: map[string]string{"from": "6", "to": "7"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"from", "to"} {
			if f := facets[p]; !f.HasRange || f.Min != 3.5 || f.Max != 9 {
				t.Errorf("%s: scale %+v, want 3.5 - 9", p, f)
			}
		}
	})
}

func ptr(v float64) *float64 { return &v }
