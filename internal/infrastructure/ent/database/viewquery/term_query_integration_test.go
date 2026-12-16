//go:build dbintegration

package viewquery_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/viewquery"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// TestRunTermView - a View of terms: by default its vocabularies' trees
// (the vocabularies by weight, a parent before its children, each level
// by weight, then name), the filters by vocabulary and parent (the current
// term's children: contextual), the order by name in the page's language,
// paging.
func TestRunTermView(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		vocabulary := func(name, slug string, weight int) int {
			t.Helper()
			v, err := client.TaxonomyVocabulary.Create().SetName(name).SetSlug(slug).SetWeight(weight).Save(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return v.ID
		}
		ids := map[string]int{}
		term := func(vid int, name string, weight int, parent string) {
			t.Helper()
			q := client.TaxonomyTermData.Create().SetVid(vid).SetName(name).SetSlug(name).SetWeight(weight).SetCreatedBy(1)
			if parent != "" {
				q = q.SetParentID(ids[parent])
			}
			created, err := q.Save(ctx)
			if err != nil {
				t.Fatal(err)
			}
			ids[name] = created.ID
		}
		sections := vocabulary("Sections", "sections", 0)
		makers := vocabulary("Makers", "makers", -1)
		term(sections, "tables", 0, "")
		term(sections, "chairs", 0, "")
		term(sections, "stools", 1, "chairs")
		term(sections, "armchairs", 0, "chairs")
		term(sections, "desks", 0, "tables")
		term(makers, "oakwright", 0, "")

		engine := viewquery.New(entClient(db))
		names := func(terms entity.TaxonomyTerms) []string {
			out := make([]string, len(terms))
			for i, t := range terms {
				out[i] = t.Name
			}
			return out
		}
		check := func(ctx context.Context, what string, params entity.ViewRunParams, total int, want ...string) {
			t.Helper()
			got, n, err := engine.RunTermView(ctx, params)
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if n != total || !slices.Equal(names(got), want) {
				t.Errorf("%s: %d %v, want %d %v", what, n, names(got), total, want)
			}
		}
		sort := func(b entity.ViewSortBuiltin, dir string) []entity.ViewRunSort {
			return []entity.ViewRunSort{{Builtin: b, Direction: dir}}
		}
		filter := func(b entity.ViewFilterBuiltinField, op entity.ViewFilterOperator, value string) entity.ViewFilterDef {
			return entity.ViewFilterDef{BuiltinField: b, Operator: op, Value: value}
		}

		check(ctx, "every term, the trees", entity.ViewRunParams{}, 6, "oakwright", "chairs", "armchairs", "stools", "tables", "desks")
		check(ctx, "the trees, descending", entity.ViewRunParams{Sorts: sort(entity.ViewSortBuiltinTermTree, "desc")}, 6,
			"desks", "tables", "stools", "armchairs", "chairs", "oakwright")
		check(ctx, "by name", entity.ViewRunParams{Sorts: sort(entity.ViewSortBuiltinTermName, "asc")}, 6,
			"armchairs", "chairs", "desks", "oakwright", "stools", "tables")

		ofSections := filter(entity.ViewFilterBuiltinTermVocabulary, entity.ViewFilterOperatorEq, strconv.Itoa(sections))
		check(ctx, "a vocabulary", entity.ViewRunParams{Filters: entity.ViewFilterDefs{ofSections}}, 5, "chairs", "armchairs", "stools", "tables", "desks")
		both := filter(entity.ViewFilterBuiltinTermVocabulary, entity.ViewFilterOperatorIn, strconv.Itoa(makers)+", "+strconv.Itoa(sections))
		check(ctx, "two vocabularies", entity.ViewRunParams{Filters: entity.ViewFilterDefs{both}}, 6, "oakwright", "chairs", "armchairs", "stools", "tables", "desks")
		top := filter(entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorEmpty, "")
		check(ctx, "the top level", entity.ViewRunParams{Filters: entity.ViewFilterDefs{ofSections, top}}, 2, "chairs", "tables")
		nested := filter(entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorNotEmpty, "")
		check(ctx, "under another", entity.ViewRunParams{Filters: entity.ViewFilterDefs{nested}}, 3, "armchairs", "stools", "desks")

		children := filter(entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorEq, "")
		children.Contextual = true
		check(ctx, "the current term's children", entity.ViewRunParams{Filters: entity.ViewFilterDefs{children}, ContextTermID: ids["chairs"]}, 2, "armchairs", "stools")
		check(ctx, "no current term", entity.ViewRunParams{Filters: entity.ViewFilterDefs{children}}, 0)

		exposed := entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinTermVocabulary, Operator: entity.ViewFilterOperatorEq, Exposed: true, ExposedParam: "of"}
		check(ctx, "exposed, chosen", entity.ViewRunParams{Filters: entity.ViewFilterDefs{exposed}, QueryParams: map[string]string{"of": strconv.Itoa(makers)}}, 1, "oakwright")
		check(ctx, "exposed, not chosen", entity.ViewRunParams{Filters: entity.ViewFilterDefs{exposed}}, 6, "oakwright", "chairs", "armchairs", "stools", "tables", "desks")

		check(ctx, "a page", entity.ViewRunParams{PageSize: 2, Page: 2}, 6, "armchairs", "stools")
		check(ctx, "past the last page", entity.ViewRunParams{PageSize: 2, Page: 4}, 6)
		check(ctx, "skipped", entity.ViewRunParams{PageSize: 2, Skip: 1}, 5, "chairs", "armchairs")

		// The order by name in the page's language: its names.
		entity.SetTextTranslator(func(lang, kind, ref string) (string, bool) {
			if lang == "de" && kind == entity.TextTermName && ref == strconv.Itoa(ids["tables"]) {
				return "a table", true
			}
			return "", false
		})
		t.Cleanup(func() { entity.SetTextTranslator(nil) })
		got, _, err := engine.RunTermView(i18n.WithLang(ctx, "de"), entity.ViewRunParams{Sorts: sort(entity.ViewSortBuiltinTermName, "asc"), PageSize: 1})
		if err != nil || len(got) != 1 || got[0].ID != ids["tables"] {
			t.Errorf("by name in German: %v %v", names(got), err)
		}

		// A term comes with its vocabulary.
		got, _, err = engine.RunTermView(ctx, entity.ViewRunParams{PageSize: 1})
		if err != nil || len(got) != 1 || got[0].Vocabulary.Slug != "makers" {
			t.Errorf("the vocabulary: %+v %v", got, err)
		}
	})
}

// TestRunTermViewFieldsAndCounts - a View of terms filtered by its
// vocabulary's fields (their values in the terms' records) and by the
// number of a term's items, sorted by it: the published items the
// visitor may view, not on moderation nor in the trash, of the counted
// types only when named.
func TestRunTermViewFieldsAndCounts(t *testing.T) {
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
		sections, err := client.TaxonomyVocabulary.Create().SetName("Sections").SetSlug("sections").Save(ctx)
		check(err)
		ids := map[string]int{}
		for i, name := range []string{"tables", "chairs", "stools", "shelves"} {
			term, err := client.TaxonomyTermData.Create().SetVid(sections.ID).SetName(name).SetSlug(name).SetWeight(i).SetCreatedBy(1).Save(ctx)
			check(err)
			ids[name] = term.ID
		}

		// The items: tables - two chairs-type items, one page, one
		// unpublished, one on moderation, one in the trash; chairs - one
		// item and one only editors view; stools - one page.
		nid := 0
		item := func(typ string, terms []string, set func(*generated.NodeUpdateOne) *generated.NodeUpdateOne) {
			t.Helper()
			nid++
			seedNode(t, db, nid, typ, typ, typ+"/"+strconv.Itoa(nid))
			if set != nil {
				check(set(client.Node.UpdateOneID(nid)).Exec(ctx))
			}
			for _, name := range terms {
				check(client.TaxonomyIndex.Create().SetNid(nid).SetTid(ids[name]).SetCreatedAt(now).Exec(ctx))
			}
		}
		item("chair", []string{"tables", "chairs"}, nil)
		item("chair", []string{"tables"}, nil)
		item("page", []string{"tables", "stools"}, nil)
		item("chair", []string{"tables"}, func(u *generated.NodeUpdateOne) *generated.NodeUpdateOne { return u.SetStatus(0) })
		item("chair", []string{"tables"}, func(u *generated.NodeUpdateOne) *generated.NodeUpdateOne { return u.SetOnModeration(1) })
		item("chair", []string{"tables"}, func(u *generated.NodeUpdateOne) *generated.NodeUpdateOne { return u.SetDeletedAt(now) })
		item("chair", []string{"chairs"}, func(u *generated.NodeUpdateOne) *generated.NodeUpdateOne { return u.SetViewRoles("editor") })

		// The vocabulary's field: tables 3, chairs 1, stools none, shelves 5.
		rank, err := client.FieldStorageDef.Create().SetMachineName("field_rank").SetFieldType(string(entity.FieldTypeNumber)).
			SetConfig(map[string]any{}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		set, err := client.ContentTypeDef.Create().SetMachineName("sections_fields").SetLabel("Sections").SetStatus(1).SetEmbedded(true).
			SetVocabularyID(sections.ID).SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		for name, value := range map[string]float64{"tables": 3, "chairs": 1, "shelves": 5} {
			record, err := client.FieldRecord.Create().SetTermID(ids[name]).SetContentTypeID(set.ID).Save(ctx)
			check(err)
			check(client.FieldValueNumber.Create().SetRecordID(record.ID).SetFieldID(rank.ID).SetValue(value).Exec(ctx))
		}
		check(client.FieldRecord.Create().SetTermID(ids["stools"]).SetContentTypeID(set.ID).Exec(ctx))
		storages := map[int]entity.FieldStorageDef{rank.ID: {ID: rank.ID, MachineName: "field_rank", FieldType: entity.FieldTypeNumber, Config: map[string]any{}}}

		engine := viewquery.New(client)
		guest := entity.WithContentVisitor(ctx, entity.ContentVisitor{ItemRoles: true})
		names := func(terms entity.TaxonomyTerms) []string {
			out := make([]string, len(terms))
			for i, t := range terms {
				out[i] = t.Name
			}
			return out
		}
		run := func(ctx context.Context, what string, params entity.ViewRunParams, want ...string) {
			t.Helper()
			params.FieldStorages = storages
			got, n, err := engine.RunTermView(ctx, params)
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if n != len(want) || !slices.Equal(names(got), want) {
				t.Errorf("%s: %d %v, want %v", what, n, names(got), want)
			}
		}
		byField := func(op entity.ViewFilterOperator, value string) entity.ViewFilterDef {
			return entity.ViewFilterDef{FieldStorageID: &rank.ID, Operator: op, Value: value}
		}
		byCount := func(op entity.ViewFilterOperator, value string) entity.ViewFilterDef {
			return entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinTermCount, Operator: op, Value: value}
		}
		mostFirst := []entity.ViewRunSort{{Builtin: entity.ViewSortBuiltinTermCount, Direction: "desc"}, {Builtin: entity.ViewSortBuiltinTermName, Direction: "asc"}}

		run(ctx, "a field, at least", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byField(entity.ViewFilterOperatorGte, "3")}}, "tables", "shelves")
		run(ctx, "a field, set", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byField(entity.ViewFilterOperatorNotEmpty, "")}}, "tables", "chairs", "shelves")
		run(ctx, "a field, not set", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byField(entity.ViewFilterOperatorEmpty, "")}}, "stools")
		run(ctx, "a field, none matches", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byField(entity.ViewFilterOperatorGte, "9")}})

		run(ctx, "with items", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorNotEmpty, "")}}, "tables", "chairs", "stools")
		run(guest, "with items a guest views", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorNotEmpty, "")}}, "tables", "chairs", "stools")
		run(ctx, "without items", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorEmpty, "")}}, "shelves")
		run(ctx, "at least 2", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorGte, "2")}}, "tables", "chairs")
		run(guest, "at least 2 a guest views", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorGte, "2")}}, "tables")
		run(ctx, "at most 1", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorLte, "1")}}, "stools", "shelves")
		run(ctx, "of chairs, with items", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byCount(entity.ViewFilterOperatorNotEmpty, "")}, CountContentTypes: []string{"chair"}}, "tables", "chairs")

		run(ctx, "the most items first", entity.ViewRunParams{Sorts: mostFirst}, "tables", "chairs", "stools", "shelves")
		run(ctx, "the fewest first", entity.ViewRunParams{Sorts: []entity.ViewRunSort{{Builtin: entity.ViewSortBuiltinTermCount, Direction: "asc"}, {Builtin: entity.ViewSortBuiltinTermName, Direction: "asc"}}},
			"shelves", "stools", "chairs", "tables")
		run(guest, "of pages, the most first", entity.ViewRunParams{Sorts: mostFirst, CountContentTypes: []string{"page"}}, "stools", "tables", "chairs", "shelves")
		run(ctx, "a field and a number", entity.ViewRunParams{Filters: entity.ViewFilterDefs{byField(entity.ViewFilterOperatorNotEmpty, ""), byCount(entity.ViewFilterOperatorNotEmpty, "")}, Sorts: mostFirst},
			"tables", "chairs")
	})
}
