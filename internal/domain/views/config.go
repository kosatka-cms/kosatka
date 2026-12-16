package views

import (
	"context"
	"fmt"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/fallback"
)

// Config - a display's configuration as a run and its rendering use it:
// View - the display with its settings resolved (against the View's
// Default display, or the published snapshot's), its filters, sort
// criteria and fields.
type Config struct {
	View    entity.ViewDisplayDef
	Filters entity.ViewFilterDefs
	Sorts   entity.ViewSortDefs
	Fields  entity.ViewFieldDefs
	// Published - from the display's published snapshot.
	Published bool
}

// RunContext - what a run takes besides the configuration: the query
// string's values (exposed filters, the visitors' sort, the glossary
// letter), the page (1-based; 0 - the first) and the contextual filters'
// values - CreatedByID (created_by: a profile, a URL argument, the
// rendered node's author), NodeID (the rendered node: contextual node
// filters, and it is left out of the results), TermID (has_current_term).
type RunContext struct {
	QueryParams map[string]string
	Page        int
	CreatedByID int
	NodeID      int
	TermID      int
}

// PublishedConfig - see Service.PublishedConfig.
func (s *DefaultService) PublishedConfig(ctx context.Context, view entity.ViewDisplayDef) (Config, error) {
	return s.publishedConfig(ctx, view, true)
}

// LiveConfig - see Service.LiveConfig.
func (s *DefaultService) LiveConfig(ctx context.Context, view entity.ViewDisplayDef) (Config, error) {
	return s.liveConfig(ctx, view, true)
}

// publishedConfig - PublishedConfig; without withFields the live
// configuration's fields aren't loaded (a run needs none).
func (s *DefaultService) publishedConfig(ctx context.Context, view entity.ViewDisplayDef, withFields bool) (Config, error) {
	if view.PublishedAt != nil {
		snap, err := s.DecodePublishedSnapshot(view)
		if err == nil {
			return Config{View: snap.Settings.ApplyTo(view), Filters: snap.Filters, Sorts: snap.Sorts, Fields: snap.Fields, Published: true}, nil
		}
		fallback.Log(s.logger, fmt.Errorf("decoding the published snapshot (viewID %v): %w", view.ID, err), "a View's published version is unreadable: its live one shown", "viewID", view.ID)
	}
	return s.liveConfig(ctx, view, withFields)
}

// liveConfig - LiveConfig, its fields only withFields.
func (s *DefaultService) liveConfig(ctx context.Context, view entity.ViewDisplayDef, withFields bool) (Config, error) {
	effective, err := s.EffectiveSettings(ctx, view)
	if err != nil {
		return Config{}, fmt.Errorf("resolving effective settings (viewID %v): %w", view.ID, err)
	}
	cfg := Config{View: effective}
	if cfg.Filters, err = s.EffectiveFiltersByView(ctx, view); err != nil {
		return Config{}, fmt.Errorf("loading view filters (viewID %v): %w", view.ID, err)
	}
	if cfg.Sorts, err = s.EffectiveSortsByView(ctx, view); err != nil {
		return Config{}, fmt.Errorf("loading view sorts (viewID %v): %w", view.ID, err)
	}
	if withFields {
		if cfg.Fields, err = s.EffectiveFieldsByView(ctx, view); err != nil {
			return Config{}, fmt.Errorf("loading view fields (viewID %v): %w", view.ID, err)
		}
	}
	return cfg, nil
}

// RunConfig - see Service.RunConfig.
func (s *DefaultService) RunConfig(ctx context.Context, cfg Config, rc RunContext) (entity.Nodes, int, error) {
	return s.runView(ctx, cfg.View, cfg.Filters, cfg.Sorts, rc.QueryParams, max(rc.Page, 1), rc.CreatedByID, rc.NodeID, rc.TermID)
}

// RunCommentConfig - see Service.RunCommentConfig.
func (s *DefaultService) RunCommentConfig(ctx context.Context, cfg Config, rc RunContext) (entity.Comments, int, error) {
	return s.runCommentView(ctx, cfg.View, cfg.Filters, cfg.Sorts, rc.QueryParams, max(rc.Page, 1), rc.CreatedByID)
}

// RunTermConfig - see Service.RunTermConfig.
func (s *DefaultService) RunTermConfig(ctx context.Context, cfg Config, rc RunContext) (entity.TaxonomyTerms, int, error) {
	sorts := cfg.Sorts.SortBySortOrder().WithChoice(rc.QueryParams[entity.ViewSortParam])
	runSorts := make([]entity.ViewRunSort, len(sorts))
	for i, sd := range sorts {
		runSorts[i] = entity.ViewRunSort{Builtin: sd.BuiltinField, Direction: sd.Direction}
	}
	// The filters by the vocabularies' fields with their storages (one
	// gone is left out); no sort is by a field.
	plan, err := s.planRun(ctx, cfg.Filters, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("loading the field storages of a term view's filters (viewID %v): %w", cfg.View.ID, err)
	}
	terms, total, err := s.query.RunTermView(ctx, entity.ViewRunParams{
		Filters:           plan.filters,
		FieldStorages:     plan.fieldStorages,
		Sorts:             runSorts,
		QueryParams:       rc.QueryParams,
		PageSize:          cfg.View.PageSize,
		Page:              max(rc.Page, 1),
		Skip:              cfg.View.SkipItems,
		ContextTermID:     rc.TermID,
		CountContentTypes: cfg.View.CountContentTypeList(),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("running term view (viewID %v): %w", cfg.View.ID, err)
	}
	return terms, total, nil
}

// GlossaryOf - see Service.GlossaryOf.
func (s *DefaultService) GlossaryOf(ctx context.Context, cfg Config, queryParams map[string]string) (entity.GlossaryData, error) {
	if !cfg.View.ShowGlossary {
		return entity.GlossaryData{}, nil
	}
	return s.glossary(ctx, cfg.View, cfg.Filters, queryParams)
}

// FilterFacets - see Service.FilterFacets.
func (s *DefaultService) FilterFacets(ctx context.Context, cfg Config, rc RunContext) (map[string]entity.ViewFilterFacet, error) {
	if !slices.ContainsFunc(cfg.Filters, entity.ViewFilterDef.Faceted) {
		return nil, nil
	}
	plan, err := s.planRun(ctx, cfg.Filters, cfg.Sorts.SortBySortOrder().WithChoice(rc.QueryParams[entity.ViewSortParam]))
	if err != nil {
		return nil, fmt.Errorf("loading view field storage for the filters' facets (viewID %v): %w", cfg.View.ID, err)
	}
	eachDate, err := s.eachDateField(ctx, cfg.View)
	if err != nil {
		return nil, err
	}
	facets, err := s.query.FilterFacets(ctx, entity.ViewRunParams{
		Filters: plan.filters, ModuleFilters: plan.moduleFilters, FieldStorages: plan.fieldStorages, Sorts: plan.sorts,
		QueryParams: rc.QueryParams, EachDate: eachDate,
		ContextCreatedByID: rc.CreatedByID, ContextNodeID: rc.NodeID, ContextTermID: rc.TermID,
	})
	return entity.Wrapped(facets, err, "the facets of the view's filters (viewID %v)", cfg.View.ID)
}

// Found - see Service.Found.
func (s *DefaultService) Found(ctx context.Context, id int, query map[string]string, limit int) (entity.Nodes, int, error) {
	view, err := s.ViewByID(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if view.IsDefault || !view.IsContent() || view.Status != 1 {
		return nil, 0, fmt.Errorf("finding with a display that isn't shown (viewID %v): %w", id, entity.ErrEntityNotFound)
	}
	cfg, err := s.publishedConfig(ctx, *view, false)
	if err != nil {
		return nil, 0, err
	}
	cfg.View.PageSize = max(limit, 1)
	nodes, total, err := s.RunConfig(ctx, cfg, RunContext{QueryParams: query, Page: 1})
	if err != nil {
		return nil, 0, err
	}
	seen := make(map[int]bool, len(nodes))
	once := nodes[:0:0]
	for _, n := range nodes {
		if !seen[n.ID] {
			seen[n.ID] = true
			once = append(once, n)
		}
	}
	return once, total, nil
}

// runPublished - a run of view as visitors see it (PublishedConfig, no
// fields).
func (s *DefaultService) runPublished(ctx context.Context, view entity.ViewDisplayDef, rc RunContext) (entity.Nodes, int, error) {
	cfg, err := s.publishedConfig(ctx, view, false)
	if err != nil {
		return nil, 0, err
	}
	return s.RunConfig(ctx, cfg, rc)
}

// runPublishedComments - runPublished for a comment View.
func (s *DefaultService) runPublishedComments(ctx context.Context, view entity.ViewDisplayDef, rc RunContext) (entity.Comments, int, error) {
	cfg, err := s.publishedConfig(ctx, view, false)
	if err != nil {
		return nil, 0, err
	}
	return s.RunCommentConfig(ctx, cfg, rc)
}
