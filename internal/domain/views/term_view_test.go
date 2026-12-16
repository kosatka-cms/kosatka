package views

import (
	"context"
	"errors"
	"html/template"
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
	storage := 5
	if _, err := s.CreateViewField(ctx, entity.ViewFieldDef{ViewDisplayID: 1, FieldStorageID: &storage}); !errors.Is(err, ErrNotOfBase) {
		t.Errorf("a field on terms: %v", err)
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
	fields := BuildTermFieldInstances(ctx, viewFields)
	if len(fields) != 5 || fields[0].ID != -1 || fields[0].Config["link_to"] != "content" || fields[0].Label != "Name" {
		t.Fatalf("fields: %+v", fields)
	}
	paged := entity.TaxonomyTerm{ID: 1, Name: "Chairs", Slug: "sections/chairs", Desc: "<p>Seats with a back</p>",
		Vocabulary: entity.TaxonomyVocabulary{PublicTermPages: true}}
	pageless := entity.TaxonomyTerm{ID: 2, Name: "Oak", Slug: "oak"}
	items := BuildTermListItems(ctx, entity.TaxonomyTerms{paged, pageless}, fields)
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
