package views

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestPublishedConfig - once a display is published, visitors' runs (a
// block's, a term page's, a profile tab's - every Run* and Glossary) use
// its published version, the admin's live edits made since aside; the
// live configuration (the preview) has them. A display never published,
// or one whose published version is unreadable, runs live.
func TestPublishedConfig(t *testing.T) {
	repo := newFakeViewRepo()
	block := entity.ViewDisplayDef{ID: 1, DisplayType: entity.ViewDisplayTypeBlock, OverrideSettings: true, OverrideFilters: true, OverrideSort: true, OverrideFields: true, PageSize: 5, Label: "Latest"}
	repo.displays[block.ID] = block
	repo.filters[1] = entity.ViewFilterDef{ID: 1, ViewDisplayID: block.ID, BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"}
	s := newTestViewService(repo)
	ctx := t.Context()

	published, err := s.PublishDisplay(ctx, block.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Edits after publishing: a filter, a page size.
	repo.filters[2] = entity.ViewFilterDef{ID: 2, ViewDisplayID: block.ID, BuiltinField: entity.ViewFilterBuiltinPromote, Operator: entity.ViewFilterOperatorEq, Value: "1"}
	edited := *published
	edited.PageSize = 50
	repo.displays[block.ID] = edited

	cfg, err := s.PublishedConfig(ctx, edited)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Published || len(cfg.Filters) != 1 || cfg.View.PageSize != 5 || cfg.View.ID != block.ID {
		t.Errorf("published: %+v", cfg)
	}
	live, err := s.LiveConfig(ctx, edited)
	if err != nil {
		t.Fatal(err)
	}
	if live.Published || len(live.Filters) != 2 || live.View.PageSize != 50 {
		t.Errorf("live: %+v", live)
	}

	// The runs visitors' pages make: the published filter and page size.
	runs := map[string]func() error{
		"RunView":            func() error { _, _, err := s.RunView(ctx, edited, nil, 1); return err },
		"RunViewWithContext": func() error { _, _, err := s.RunViewWithContext(ctx, edited, 3, 4); return err },
		"RunViewForTerm":     func() error { _, _, err := s.RunViewForTerm(ctx, edited, 6, 1); return err },
		"RunViewForUser":     func() error { _, _, err := s.RunViewForUser(ctx, edited, 3, 1); return err },
	}
	for name, run := range runs {
		repo.runs = nil
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(repo.runs) != 1 || len(repo.runs[0].Filters) != 1 || repo.runs[0].PageSize != 5 {
			t.Errorf("%s ran %+v, want the published version", name, repo.runs)
		}
	}

	// Never published - live.
	fresh := entity.ViewDisplayDef{ID: 7, DisplayType: entity.ViewDisplayTypeBlock, OverrideSettings: true, OverrideFilters: true, OverrideSort: true, OverrideFields: true, PageSize: 9}
	repo.displays[fresh.ID] = fresh
	if cfg, err := s.PublishedConfig(ctx, fresh); err != nil || cfg.Published || cfg.View.PageSize != 9 {
		t.Errorf("never published: %+v %v", cfg, err)
	}
	// An unreadable published version - live.
	now := time.Now()
	broken := fresh
	broken.PublishedAt, broken.PublishedSnapshot = &now, "{not json"
	if cfg, err := s.PublishedConfig(ctx, broken); err != nil || cfg.Published || cfg.View.PageSize != 9 {
		t.Errorf("unreadable: %+v %v", cfg, err)
	}
}

// TestRunLeavesOutGoneFields - a criterion whose field is gone (a
// published version can name a field deleted since) is left out of the
// run instead of failing it; the rest apply.
func TestRunLeavesOutGoneFields(t *testing.T) {
	repo := newFakeViewRepo()
	s := newTestViewService(repo)
	s.contentTypeRepo = &fakeListTypes{storages: map[int]entity.FieldStorageDef{2: {ID: 2, MachineName: "field_kept", FieldType: entity.FieldTypeText}}}
	gone, kept := 1, 2
	cfg := Config{
		View: entity.ViewDisplayDef{ID: 1, PageSize: 10},
		Filters: entity.ViewFilterDefs{
			{FieldStorageID: &gone, Operator: entity.ViewFilterOperatorEq, Value: "x"},
			{FieldStorageID: &kept, Operator: entity.ViewFilterOperatorEq, Value: "y"},
			{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"},
		},
		Sorts: entity.ViewSortDefs{{FieldStorageID: &gone, Direction: "desc"}, {BuiltinField: entity.ViewSortBuiltinCreatedAt, Direction: "desc"}},
	}
	if _, _, err := s.RunConfig(t.Context(), cfg, RunContext{}); err != nil {
		t.Fatal(err)
	}
	run := repo.runs[0]
	if len(run.Filters) != 2 || *run.Filters[0].FieldStorageID != kept || len(run.Sorts) != 1 || run.Sorts[0].Builtin != entity.ViewSortBuiltinCreatedAt {
		t.Errorf("the run: filters %+v, sorts %+v", run.Filters, run.Sorts)
	}
	if run.Page != 1 {
		t.Errorf("page %d, want 1 (none given)", run.Page)
	}
}

// TestFilterFacetsOfConfig - the filters' facets are asked with the
// display's filters, the page's values and what the page is of; no filter
// following what is found - not asked at all; one counting its options or
// showing its range is asked as one offering only what is found.
func TestFilterFacetsOfConfig(t *testing.T) {
	repo := newFakeViewRepo()
	s := newTestViewService(repo)
	street, shows := 2, 3
	s.contentTypeRepo = &fakeListTypes{storages: map[int]entity.FieldStorageDef{
		street: {ID: street, MachineName: "street", FieldType: entity.FieldTypeTaxonomy},
		shows:  {ID: shows, MachineName: "shows", FieldType: entity.FieldTypeDate},
	}}
	cfg := Config{
		View:    entity.ViewDisplayDef{ID: 1, PageSize: 10, EachDateFieldStorageID: &shows},
		Filters: entity.ViewFilterDefs{{FieldStorageID: &street, Operator: entity.ViewFilterOperatorEq, Exposed: true, ExposedParam: "street"}},
		Sorts: entity.ViewSortDefs{
			{BuiltinField: entity.ViewSortBuiltinCreatedAt, Direction: "desc", ExposedKey: "new"},
			{BuiltinField: entity.ViewSortBuiltinViews, Direction: "desc", ExposedKey: "popular"},
		},
	}
	rc := RunContext{QueryParams: map[string]string{"street": "7", entity.ViewSortParam: "popular"}, CreatedByID: 4}
	if facets, err := s.FilterFacets(t.Context(), cfg, rc); facets != nil || err != nil || len(repo.runs) != 0 {
		t.Errorf("no such filter: %v, %v, asked %d times", facets, err, len(repo.runs))
	}
	for _, follows := range []func(f *entity.ViewFilterDef){
		func(f *entity.ViewFilterDef) { f.OptionCounts = true },
		func(f *entity.ViewFilterDef) { f.ShowRange = true },
		func(f *entity.ViewFilterDef) { f.ShowSlider = true },
	} {
		asked := cfg
		asked.Filters = slices.Clone(cfg.Filters)
		follows(&asked.Filters[0])
		if _, err := s.FilterFacets(t.Context(), asked, rc); err != nil {
			t.Fatal(err)
		}
	}
	if len(repo.runs) != 3 {
		t.Fatalf("counts, the range or a slider: asked %d times", len(repo.runs))
	}
	repo.runs = nil
	cfg.Filters[0].FoundOnly = true
	if _, err := s.FilterFacets(t.Context(), cfg, rc); err != nil {
		t.Fatal(err)
	}
	if len(repo.runs) != 1 {
		t.Fatalf("asked %d times", len(repo.runs))
	}
	got := repo.runs[0]
	if len(got.Filters) != 1 || got.QueryParams["street"] != "7" || got.ContextCreatedByID != 4 || got.EachDate == nil || got.EachDate.ID != shows {
		t.Errorf("asked %+v", got)
	}
	// Sorted by the number of views, a list has only what was viewed.
	if len(got.Sorts) == 0 || got.Sorts[0].Builtin != entity.ViewSortBuiltinViews {
		t.Errorf("the sorts: %+v, want the one chosen first", got.Sorts)
	}
}

// TestFound - what a display finds as visitors see it, for a module's map:
// its published version, the page's query, the limit as its page size,
// an item shown on several dates once; a disabled display, a View's
// Default and a comment View's - not found.
func TestFound(t *testing.T) {
	repo := newFakeViewRepo()
	s := newTestViewService(repo)
	ctx := t.Context()
	page := entity.ViewDisplayDef{ID: 1, Status: 1, DisplayType: entity.ViewDisplayTypePage, OverrideSettings: true, OverrideFilters: true, OverrideSort: true, OverrideFields: true, PageSize: 10, SkipItems: 2}
	repo.displays[page.ID] = page
	repo.filters[1] = entity.ViewFilterDef{ID: 1, ViewDisplayID: page.ID, BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"}
	if _, err := s.PublishDisplay(ctx, page.ID); err != nil {
		t.Fatal(err)
	}
	repo.filters[2] = entity.ViewFilterDef{ID: 2, ViewDisplayID: page.ID, BuiltinField: entity.ViewFilterBuiltinPromote, Operator: entity.ViewFilterOperatorEq, Value: "1"}
	repo.found = entity.Nodes{{ID: 5}, {ID: 6}, {ID: 5}}

	nodes, total, err := s.Found(ctx, page.ID, map[string]string{"rooms": "2"}, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].ID != 5 || nodes[1].ID != 6 || total != 3 {
		t.Errorf("found %+v, total %d", nodes, total)
	}
	run := repo.runs[len(repo.runs)-1]
	if run.PageSize != 500 || run.Page != 1 || run.Skip != 2 || run.QueryParams["rooms"] != "2" || len(run.Filters) != 1 {
		t.Errorf("ran %+v", run)
	}

	for name, d := range map[string]entity.ViewDisplayDef{
		"disabled": {ID: 2, Status: 0},
		"default":  {ID: 3, Status: 1, IsDefault: true},
		"comments": {ID: 4, Status: 1, BaseEntity: entity.ViewBaseEntityComment},
	} {
		repo.displays[d.ID] = d
		if _, _, err := s.Found(ctx, d.ID, nil, 10); !errors.Is(err, entity.ErrEntityNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
	}
	if _, _, err := s.Found(ctx, 99, nil, 10); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("missing: %v", err)
	}
}
