package maps

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/maps/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Controller - the module's settings page, the content form's map
// settings and the View map block's markers.
type Controller struct {
	*modulekit.BaseController
	service       *Service
	refreshBlocks func()
}

// NewController creates a Controller; refreshBlocks rebuilds the blocks'
// cache (the View map blocks hold the settings).
func NewController(base *modulekit.BaseController, service *Service, refreshBlocks func()) *Controller {
	base.SetLogger(base.Logger().With("component", "maps.handler"))
	return &Controller{BaseController: base, service: service, refreshBlocks: refreshBlocks}
}

// Settings renders GET /admin/config/maps: the tile server, its
// attribution and zoom, the loading on a click.
func (c *Controller) Settings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := c.AdminPageData(r)
	data["title"] = i18n.T(ctx, "Maps")
	data["pageSEO"] = modulekit.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", data["title"])}
	data["settings"] = c.service.Settings(ctx)
	data["defaults"] = defaultSettings()
	data["saved"] = r.URL.Query().Get("saved") == "1"
	data["error"] = r.URL.Query().Get("error")
	c.RenderOrFail(w, r, "admin/maps.html", data)
}

// SaveSettings handles POST /admin/config/maps. A wrong tile address
// sends the page back with what was typed and the reason.
func (c *Controller) SaveSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		c.RenderBadForm(w, r)
		return
	}
	ctx := r.Context()
	zoom, _ := strconv.Atoi(r.FormValue("max_zoom"))
	st := Settings{TileURL: strings.TrimSpace(r.FormValue("tile_url")), Attribution: r.FormValue("attribution"),
		MaxZoom: zoom, ClickToLoad: r.FormValue("click_to_load") == "1"}
	if st.TileURL != "" {
		if reason := tileURLError(st.TileURL); reason != "" {
			data := c.AdminPageData(r)
			data["title"] = i18n.T(ctx, "Maps")
			data["pageSEO"] = modulekit.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", data["title"])}
			data["settings"] = st
			data["defaults"] = defaultSettings()
			data["error"] = reason
			w.WriteHeader(http.StatusUnprocessableEntity)
			c.RenderOrFail(w, r, "admin/maps.html", data)
			return
		}
	}
	if err := c.service.SaveSettings(ctx, st); err != nil {
		c.LogFailure(err, "saving the map settings")
		http.Redirect(w, r, manifest.AdminPath+"?error=save", http.StatusSeeOther)
		return
	}
	if c.refreshBlocks != nil {
		c.refreshBlocks()
	}
	http.Redirect(w, r, manifest.AdminPath+"?saved=1", http.StatusSeeOther)
}

// tilesResponse - the map settings a script needs (the content form's
// map): the tile server, its attribution, its closest zoom.
type tilesResponse struct {
	URL         string `json:"url"`
	Attribution string `json:"attribution"`
	MaxZoom     int    `json:"maxZoom"`
}

// Tiles handles GET /api/maps/tiles: the map settings of the content
// form's point picking (signed in: the editors).
func (c *Controller) Tiles(w http.ResponseWriter, r *http.Request) {
	st := c.service.Settings(r.Context())
	httputil.SendJSON(w, http.StatusOK, tilesResponse{URL: st.TileURL, Attribution: st.Attribution, MaxZoom: st.MaxZoom})
}

// viewMapResponse - the View map block's markers: Points, Found - how many
// items the View finds, More - it finds more than the map shows.
type viewMapResponse struct {
	Points []point `json:"points"`
	Found  int     `json:"found"`
	More   bool    `json:"more,omitempty"`
}

// ViewMap handles GET /api/maps/view-map/{id}?<the page's query>: the
// markers of the View map block placement id - what its View finds with
// the filters of the page it is on. 404 - no such block for the visitor,
// or its View or field gone.
func (c *Controller) ViewMap(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, ok := c.PluginPlacement(r, id)
	if !ok || p.PluginIDValue() != manifest.PluginBlockViewMap {
		http.NotFound(w, r)
		return
	}
	points, found, more, err := c.service.viewPoints(r.Context(), p, modulekit.ViewQuery(r.URL.Query()))
	switch {
	case errors.Is(err, errNoMap) || modulekit.IsNotFound(err):
		http.NotFound(w, r)
		return
	case err != nil:
		c.LogFailure(err, "listing a View map's markers", "placement", id)
		httputil.SendJSON(w, http.StatusInternalServerError, viewMapResponse{Points: []point{}})
		return
	}
	httputil.SendJSON(w, http.StatusOK, viewMapResponse{Points: points, Found: found, More: more})
}
