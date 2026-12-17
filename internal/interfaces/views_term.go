package interfaces

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"maps"
	"net/http"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/pagination"
)

// renderTermViewPage is ViewPageFallback's path for a View of terms (as
// visitors see it: views.Service.PublishedConfig), in the page's language:
// its list (dynamic/term_list.html) or its theme template's, with page
// links. No glossary, no exposed-filters form.
func (c *DynamicContentController) renderTermViewPage(w http.ResponseWriter, r *http.Request, display *entity.ViewDisplayDef, unpublishedPreview bool) bool {
	ctx := r.Context()
	cfg, err := c.viewStateOf(ctx, *display)
	if err != nil {
		c.LogFailure(err, "error resolving term view settings", "viewID", display.ID)
		httputil.InternalServerError(w)
		return true
	}
	localized := entity.LocalizeView(i18n.FromContext(ctx), cfg.View)
	view := &localized
	page := c.GetPageNumber(r)
	terms, total, err := c.viewService.RunTermConfig(ctx, cfg, views.RunContext{QueryParams: QueryFilterValues(r.URL.Query()), Page: page})
	if err != nil {
		c.LogFailure(err, "error running term view", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}

	src, err := c.termListSources(ctx, *view)
	if err != nil {
		c.LogFailure(err, "error resolving where a term view's terms link", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}
	list, err := views.TermListData(ctx, src, *view, cfg.Fields, terms)
	if err != nil {
		c.LogFailure(err, "error building term view items", "viewID", view.ID)
		httputil.InternalServerError(w)
		return true
	}

	label, pageSEO := viewPageSEO(view, nil, nil, view.URLPath, page, r.URL.Query())
	data := c.GetCommonData(r)
	maps.Copy(data, list)
	data["total"] = total
	data["title"] = label
	c.setPathTrail(data, "/"+view.URLPath, label)
	data["pageSEO"] = pageSEO
	data["viewUnpublished"] = unpublishedPreview
	data["viewURLPath"] = view.URLPath
	data["showPagination"] = view.ShowPagination
	pager := pagination.New(page, total, view.PageSize, "/"+view.URLPath, r.URL.Query())
	data["pagination"] = pager
	if view.ThemeTemplate != "" {
		var themePager *pagination.Pagination
		if view.ShowPagination {
			themePager = pager
		}
		html, ok, err := c.renderThemeTermViewList(ctx, src, *view, cfg.Fields, terms, total, themePager)
		if err != nil {
			c.LogFailure(err, "error rendering term view theme template", "viewID", view.ID)
		} else if ok {
			data["themeListHTML"] = html
		}
	}
	c.RenderOrFail(w, r, "dynamic/term_list.html", data)
	return true
}

// renderThemeTermViewList - renderThemeViewList for a View of terms (its
// theme template, view.ThemeTemplate): the template gets
// service.ThemeTermListData and the total.
func (c *DynamicContentController) renderThemeTermViewList(ctx context.Context, src views.TermListSources, view entity.ViewDisplayDef, viewFields entity.ViewFieldDefs, terms entity.TaxonomyTerms, total int, pager *pagination.Pagination) (template.HTML, bool, error) {
	if !views.ThemeTemplateExists(ctx, view.ThemeTemplate) {
		return "", false, nil
	}
	data, err := service.ThemeTermListData(ctx, src, c.termFields, view, viewFields, terms)
	if err != nil {
		return "", true, err
	}
	data["total"] = total
	return c.renderThemeView(ctx, view.ThemeTemplate, withRequestContext(ctx, data), pager)
}

// renderTermViewBlock - a View block of terms on the page of the term
// termID (a filter reads it: entity.ViewFilterDef.ReadsCurrentTerm), its
// first page.
func (c *DynamicContentController) renderTermViewBlock(ctx context.Context, cfg views.Config, termID int) (template.HTML, error) {
	view := cfg.View
	terms, total, err := c.viewService.RunTermConfig(ctx, cfg, views.RunContext{Page: 1, TermID: termID})
	if err != nil {
		return "", fmt.Errorf("error running term view for a term page's block: %w", err)
	}
	src, err := c.termListSources(ctx, view)
	if err != nil {
		return "", err
	}
	if view.ThemeTemplate != "" {
		if html, ok, err := c.renderThemeTermViewList(ctx, src, view, cfg.Fields, terms, total, nil); ok {
			return views.WithViewTexts(ctx, view, total, html), err
		}
	}
	data, err := views.TermListData(ctx, src, view, cfg.Fields, terms)
	if err != nil {
		return "", fmt.Errorf("error building a term page's term view block items: %w", err)
	}
	data["total"] = total
	data["isViewBlock"] = true
	data["viewID"] = view.ID
	var buf bytes.Buffer
	withRequestContext(ctx, data)
	if err := c.templateService.RenderNamed(&buf, "content", data, "dynamic/term_list.html", "pagination.html"); err != nil {
		return "", fmt.Errorf("error rendering a term page's term view block: %w", err)
	}
	return template.HTML(buf.String()), nil
}

// AttachTermViewBlocks renders on the page of the term termID the View
// blocks that read the current term (every contextual filter of theirs
// does: entity.ViewFilterDef.ReadsCurrentTerm) - a View of terms' sections
// under it, a content View's items of it - the page shows
// (service.PlacementVisible: data is the page's). CacheService skips them
// at refresh time, as it does the content pages' contextual blocks
// (attachContextualViewBlocks).
func (c *DynamicContentController) AttachTermViewBlocks(ctx context.Context, data map[string]any, termID int) {
	raw, _ := data["viewBlockContent"].(map[int]template.HTML)
	var out map[int]template.HTML
	for _, placements := range c.sidebarDataFor(ctx).BlockPlacements {
		for _, bp := range placements {
			if !bp.Placement.IsView() || bp.ViewDisplay == nil || !service.PlacementVisible(bp.Placement, data) {
				continue
			}
			cfg, err := c.viewService.PublishedConfig(ctx, *bp.ViewDisplay)
			if err != nil {
				c.LogFailure(err, "error loading view settings for a term page's block", "placementID", bp.Placement.ID, "termID", termID)
				continue
			}
			if !readsOnlyCurrentTerm(cfg.Filters) {
				continue
			}
			var html template.HTML
			if cfg.View.IsTerm() {
				html, err = c.renderTermViewBlock(ctx, cfg, termID)
			} else if cfg.View.IsContent() {
				var nodes entity.Nodes
				var total int
				nodes, total, err = c.viewService.RunConfig(ctx, cfg, views.RunContext{Page: 1, TermID: termID})
				if err == nil {
					html, err = c.renderContentViewFragment(ctx, cfg, nodes, total, nil)
				}
			} else {
				continue
			}
			if err != nil {
				c.LogFailure(err, "error rendering a term page's view block", "placementID", bp.Placement.ID, "termID", termID)
				continue
			}
			if out == nil {
				out = make(map[int]template.HTML, len(raw)+1)
				maps.Copy(out, raw)
			}
			out[bp.Placement.ID] = html
			markCarousel(data, cfg.View)
		}
	}
	if out != nil {
		data["viewBlockContent"] = out
	}
}

// readsOnlyCurrentTerm - filters have a contextual one and every such
// reads the current term.
func readsOnlyCurrentTerm(filters entity.ViewFilterDefs) bool {
	found := false
	for _, f := range filters {
		if !f.Contextual {
			continue
		}
		if !f.ReadsCurrentTerm() {
			return false
		}
		found = true
	}
	return found
}
