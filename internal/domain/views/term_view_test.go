package views

import (
	"context"
	"errors"
	"html/template"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestTermViewRows - a View of terms takes the terms' filters, sorts and
// fields only, and a View of content none of them; its parent filter is
// the current term's (eq, contextual) or a level (empty, not_empty).
func TestTermViewRows(t *testing.T) {
	repo := newFakeViewRepo()
	repo.displays[1] = entity.ViewDisplayDef{ID: 1, BaseEntity: entity.ViewBaseEntityTerm, DisplayType: entity.ViewDisplayTypeBlock}
	repo.displays[2] = entity.ViewDisplayDef{ID: 2, BaseEntity: entity.ViewBaseEntityContent, DisplayType: entity.ViewDisplayTypeBlock}
	s := newTestViewService(repo)
	ctx := t.Context()

	filter := func(display int, b entity.ViewFilterBuiltinField, op entity.ViewFilterOperator, contextual bool) error {
		_, err := s.CreateFilter(ctx, entity.ViewFilterDef{ViewDisplayID: display, BuiltinField: b, Operator: op, Contextual: contextual})
		return err
	}
	for _, c := range []struct {
		name       string
		display    int
		builtin    entity.ViewFilterBuiltinField
		op         entity.ViewFilterOperator
		contextual bool
		want       error
	}{
		{"vocabulary", 1, entity.ViewFilterBuiltinTermVocabulary, entity.ViewFilterOperatorIn, false, nil},
		{"the current term's children", 1, entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorEq, true, nil},
		{"top level", 1, entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorEmpty, false, nil},
		{"a parent's value", 1, entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorEq, false, ErrFilterContextualUnsupported},
		{"a contextual level", 1, entity.ViewFilterBuiltinTermParent, entity.ViewFilterOperatorNotEmpty, true, ErrFilterContextualUnsupported},
		{"a content filter on terms", 1, entity.ViewFilterBuiltinStatus, entity.ViewFilterOperatorEq, false, ErrNotOfBase},
		{"a term filter on content", 2, entity.ViewFilterBuiltinTermVocabulary, entity.ViewFilterOperatorEq, false, ErrNotOfBase},
	} {
		if err := filter(c.display, c.builtin, c.op, c.contextual); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}

	if _, err := s.CreateSort(ctx, entity.ViewSortDef{ViewDisplayID: 1, BuiltinField: entity.ViewSortBuiltinTermTree, Direction: "asc"}); err != nil {
		t.Errorf("the tree: %v", err)
	}
	if _, err := s.CreateSort(ctx, entity.ViewSortDef{ViewDisplayID: 1, BuiltinField: entity.ViewSortBuiltinTitle, Direction: "asc"}); !errors.Is(err, ErrNotOfBase) {
		t.Errorf("a content sort on terms: %v", err)
	}
	if _, err := s.CreateSort(ctx, entity.ViewSortDef{ViewDisplayID: 2, BuiltinField: entity.ViewSortBuiltinTermName, Direction: "asc"}); !errors.Is(err, ErrNotOfBase) {
		t.Errorf("a term sort on content: %v", err)
	}
	if _, err := s.CreateViewField(ctx, entity.ViewFieldDef{ViewDisplayID: 1, BuiltinField: entity.ViewFieldBuiltinTermName, LinkTo: entity.ViewFieldLinkContent}); err != nil {
		t.Errorf("the name: %v", err)
	}
	// Of fields, the vocabularies' as filters and output, not sorts.
	s.contentTypeRepo = &fakeListTypes{
		vocabularySets: map[int]entity.ContentTypeDef{7: {ID: 5, MachineName: "sections_fields", VocabularyID: 7}},
		fieldsByType:   map[int]entity.FieldInstanceDefs{5: {{ID: 31, FieldStorageID: 6}}},
		storages: map[int]entity.FieldStorageDef{
			5: {ID: 5, MachineName: "body", FieldType: entity.FieldTypeText},
			6: {ID: 6, MachineName: "price_from", FieldType: entity.FieldTypeNumber},
		},
	}
	vocabularyField, contentField := 6, 5
	if _, err := s.CreateViewField(ctx, entity.ViewFieldDef{ViewDisplayID: 1, FieldStorageID: &contentField}); !errors.Is(err, ErrNotOfBase) {
		t.Errorf("a content field on terms: %v", err)
	}
	if _, err := s.CreateViewField(ctx, entity.ViewFieldDef{ViewDisplayID: 1, FieldStorageID: &vocabularyField}); err != nil {
		t.Errorf("a vocabulary's field on terms: %v", err)
	}
	if _, err := s.CreateFilter(ctx, entity.ViewFilterDef{ViewDisplayID: 1, FieldStorageID: &vocabularyField, Operator: entity.ViewFilterOperatorGte, Value: "10"}); err != nil {
		t.Errorf("a filter by a vocabulary's field: %v", err)
	}
	if _, err := s.CreateSort(ctx, entity.ViewSortDef{ViewDisplayID: 1, FieldStorageID: &vocabularyField, Direction: "asc"}); !errors.Is(err, ErrNotOfBase) {
		t.Errorf("a sort by a vocabulary's field: %v", err)
	}
	if _, err := s.CreateFilter(ctx, entity.ViewFilterDef{ViewDisplayID: 1, BuiltinField: entity.ViewFilterBuiltinTermCount, Operator: entity.ViewFilterOperatorNotEmpty}); err != nil {
		t.Errorf("has items: %v", err)
	}
	if _, err := s.CreateSort(ctx, entity.ViewSortDef{ViewDisplayID: 1, BuiltinField: entity.ViewSortBuiltinTermCount, Direction: "desc"}); err != nil {
		t.Errorf("by the number of items: %v", err)
	}
}

// TestTermViewDisplayTypes - a View of terms is a page or a block.
func TestTermViewDisplayTypes(t *testing.T) {
	s := newTestViewService(newFakeViewRepo())
	ctx := t.Context()
	if _, err := s.CreateView(ctx, entity.ViewDisplayDef{Label: "Sections", BaseEntity: entity.ViewBaseEntityTerm, DisplayType: entity.ViewDisplayTypeTerm}); !errors.Is(err, ErrDisplayTypeOfBase) {
		t.Errorf("a term page display: %v", err)
	}
	if _, err := s.UpdateView(ctx, entity.ViewDisplayDef{ID: 1, Label: "Sections", BaseEntity: entity.ViewBaseEntityTerm, DisplayType: entity.ViewDisplayTypeAttachment}); !errors.Is(err, ErrDisplayTypeOfBase) {
		t.Errorf("an attachment: %v", err)
	}
	if !entity.ViewBaseEntityTerm.AllowsDisplayType(entity.ViewDisplayTypeBlock) || !entity.ViewBaseEntityContent.AllowsDisplayType(entity.ViewDisplayTypeUserTab) {
		t.Error("a block of terms, a profile tab of content")
	}
}

// TestRunTermConfig - a View of terms runs with its filters, sorts, page
// and the term being rendered.
func TestRunTermConfig(t *testing.T) {
	repo := newFakeViewRepo()
	s := newTestViewService(repo)
	cfg := Config{
		View:    entity.ViewDisplayDef{ID: 1, BaseEntity: entity.ViewBaseEntityTerm, PageSize: 8, SkipItems: 1},
		Filters: entity.ViewFilterDefs{{BuiltinField: entity.ViewFilterBuiltinTermParent, Operator: entity.ViewFilterOperatorEq, Contextual: true}},
		Sorts:   entity.ViewSortDefs{{BuiltinField: entity.ViewSortBuiltinTermName, Direction: "desc"}},
	}
	if _, _, err := s.RunTermConfig(t.Context(), cfg, RunContext{Page: 2, TermID: 7}); err != nil {
		t.Fatal(err)
	}
	got := repo.runs[0]
	if got.ContextTermID != 7 || got.Page != 2 || got.PageSize != 8 || got.Skip != 1 || len(got.Filters) != 1 ||
		len(got.Sorts) != 1 || got.Sorts[0].Builtin != entity.ViewSortBuiltinTermName || got.Sorts[0].Direction != "desc" {
		t.Errorf("params: %+v", got)
	}
}

// TestBuildTermListItems - a term's row: its page's address when its
// vocabulary has term pages, the name, the description (HTML, or its text
// cut), the link's text (its label, else "Read more"; none without a page).
func TestBuildTermListItems(t *testing.T) {
	ctx := context.Background()
	viewFields := entity.ViewFieldDefs{
		{ID: 1, BuiltinField: entity.ViewFieldBuiltinTermName, LinkTo: entity.ViewFieldLinkContent, SortOrder: 0},
		{ID: 2, BuiltinField: entity.ViewFieldBuiltinTermDescription, SortOrder: 1},
		{ID: 3, BuiltinField: entity.ViewFieldBuiltinTermDescription, TrimLength: 9, SortOrder: 2},
		{ID: 4, BuiltinField: entity.ViewFieldBuiltinTermLink, SortOrder: 3},
		{ID: 5, BuiltinField: entity.ViewFieldBuiltinTermLink, Label: "All of them", SortOrder: 4},
		{ID: 6, BuiltinField: entity.ViewFieldBuiltinTermName, ExcludeFromDisplay: true, SortOrder: 5},
	}
	fields := BuildTermListFields(ctx, ContentListSources{}, 0, viewFields)
	if len(fields) != 5 || fields[0].ID != -1 || fields[0].Config["link_to"] != "content" || fields[0].Label != "Name" {
		t.Fatalf("fields: %+v", fields)
	}
	paged := entity.TaxonomyTerm{ID: 1, Name: "Chairs", Slug: "sections/chairs", Desc: "<p>Seats with a back</p>",
		Vocabulary: entity.TaxonomyVocabulary{PublicTermPages: true}}
	pageless := entity.TaxonomyTerm{ID: 2, Name: "Oak", Slug: "oak"}
	items, err := BuildTermListItems(ctx, TermListSources{}, nil, entity.TaxonomyTerms{paged, pageless}, fields)
	if err != nil {
		t.Fatal(err)
	}
	chairs, oak := items[0], items[1]
	if chairs.URL != "/sections/chairs" || oak.URL != "" {
		t.Errorf("addresses: %q %q", chairs.URL, oak.URL)
	}
	for id, want := range map[int]any{
		-1: "Chairs",
		-2: template.HTML("<p>Seats with a back</p>"),
		-3: "Seats wit…",
		-4: "Read more",
		-5: "All of them",
	} {
		if got := chairs.Values[id]; got != want {
			t.Errorf("value %d: %#v, want %#v", id, got, want)
		}
	}
	if oak.Values[-4] != "" || oak.Values[-5] != "" {
		t.Errorf("a link without a page: %#v %#v", oak.Values[-4], oak.Values[-5])
	}
}

// fakeItemCounts - how many items each term is on; types - the types of
// the last query.
type fakeItemCounts struct {
	counts map[int]int
	types  []string
}

func (f *fakeItemCounts) ItemCountsOfTerms(_ context.Context, _ []int, types []string) (map[int]int, error) {
	f.types = types
	return f.counts, nil
}

// fakeRecordIDs - the terms' field records by term ID.
type fakeRecordIDs map[int]int

func (f fakeRecordIDs) RecordIDs(context.Context, []int) (map[int]int, error) { return f, nil }

// TestBuildTermListItemsOfFields - a View of terms shows its vocabulary's
// fields as a content list does, read from the terms' records (an image
// with its style, the default image of a term without one); its number
// of items of the content types the View counts; its link to a list
// filtered by it when the list filters by its vocabulary, else to its
// page.
func TestBuildTermListItemsOfFields(t *testing.T) {
	ctx := context.Background()
	const price, picture = 21, 22
	set := entity.ContentTypeDef{ID: 5, MachineName: "sections_fields", VocabularyID: 7}
	types := &fakeListTypes{
		storages: map[int]entity.FieldStorageDef{
			price:   {ID: price, MachineName: "price_from", FieldType: entity.FieldTypeNumber},
			picture: {ID: picture, MachineName: "picture", FieldType: entity.FieldTypeImage},
		},
		fieldsByType: map[int]entity.FieldInstanceDefs{5: {
			{ID: 31, FieldStorageID: price, MachineName: "price_from", FieldType: entity.FieldTypeNumber},
			{ID: 32, FieldStorageID: picture, MachineName: "picture", FieldType: entity.FieldTypeImage, DefaultImageID: new(90)},
		}},
		values: map[int]map[int]any{
			101: {price: 120, picture: []int{91}},
		},
	}
	types.vocabularySets = map[int]entity.ContentTypeDef{7: set}
	viewFields := entity.ViewFieldDefs{
		{ID: 1, BuiltinField: entity.ViewFieldBuiltinTermName, LinkTo: entity.ViewFieldLinkContent},
		{ID: 2, FieldStorageID: new(price), SortOrder: 1},
		{ID: 3, FieldStorageID: new(picture), ImageStyle: "thumbnail", SortOrder: 2},
		{ID: 4, BuiltinField: entity.ViewFieldBuiltinTermCount, SortOrder: 3},
	}
	src := TermListSources{
		ContentListSources: ContentListSources{Types: types, Files: fakeListFiles{
			90: {ID: 90, URI: "public://default.png"}, 91: {ID: 91, URI: "public://chairs.png", Alt: "Chairs"},
		}},
		Records: fakeRecordIDs{1: 101},
		Counts:  &fakeItemCounts{counts: map[int]int{1: 4}},
		Links:   TermLinks{path: "catalog", params: map[int]string{7: "section"}},
	}
	view := entity.ViewDisplayDef{ID: 9, BaseEntity: entity.ViewBaseEntityTerm, CountContentTypes: "product, kit"}
	chairs := entity.TaxonomyTerm{ID: 1, Name: "Chairs", Slug: "sections/chairs", Vocabulary: entity.TaxonomyVocabulary{ID: 7, PublicTermPages: true}}
	tables := entity.TaxonomyTerm{ID: 2, Name: "Tables", Slug: "sections/tables", Vocabulary: entity.TaxonomyVocabulary{ID: 7, PublicTermPages: true}}
	brand := entity.TaxonomyTerm{ID: 3, Name: "Oakworks", Slug: "brands/oakworks", Vocabulary: entity.TaxonomyVocabulary{ID: 8, PublicTermPages: true}}
	fields, items, err := BuildTermList(ctx, src, view, viewFields, entity.TaxonomyTerms{chairs, tables, brand})
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 || fields[1].ID != price || fields[2].FieldType != entity.FieldTypeImage || fields[3].FieldType != entity.FieldTypeNumber {
		t.Fatalf("fields: %+v", fields)
	}
	got := items[0]
	if got.Values[price] != 120 || got.Values[-4] != 4 || got.Values[-1] != "Chairs" || got.Set != "sections_fields" {
		t.Errorf("chairs: %+v", got.Values)
	}
	if got.ImageFieldAlts[picture] != "Chairs" || !strings.Contains(got.ImageFieldURLs[picture], "chairs") {
		t.Errorf("chairs' picture: %q %q", got.ImageFieldURLs[picture], got.ImageFieldAlts[picture])
	}
	if got.URL != "/catalog?section=1" || got.LinkURL() != got.URL {
		t.Errorf("chairs link to %q", got.URL)
	}
	if !slices.Equal(src.Counts.(*fakeItemCounts).types, []string{"product", "kit"}) {
		t.Errorf("counted types: %v", src.Counts.(*fakeItemCounts).types)
	}
	// No record: no values but the default image; no items: 0.
	if got := items[1]; got.Values[price] != nil || got.Values[-4] != 0 || !strings.Contains(got.ImageFieldURLs[picture], "default") {
		t.Errorf("tables: %+v %v", got.Values, got.ImageFieldURLs)
	}
	// The list doesn't filter by brands: the term's page.
	if items[2].URL != "/brands/oakworks" {
		t.Errorf("a brand links to %q", items[2].URL)
	}
}
