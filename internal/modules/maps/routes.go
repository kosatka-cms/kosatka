package maps

import (
	"net/http"

	"github.com/gorilla/sessions"
	"github.com/kosatka-cms/kosatka/internal/modules/maps/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/ratelimit"
)

// RegisterRoutes registers the settings page (behind admin), the content
// form's map settings (signed in) and the View map block's markers
// (public, rate limited: each asks the View for up to viewMapLimit items).
func RegisterRoutes(r modulekit.Mux, store *sessions.CookieStore, c *Controller, admin func(http.Handler) http.Handler) {
	r.Handle("GET "+manifest.AdminPath, admin(http.HandlerFunc(c.Settings)))
	r.Handle("POST "+manifest.AdminPath, admin(http.HandlerFunc(c.SaveSettings)))
	r.Handle("GET /api/maps/tiles", modulekit.AuthMiddleware(store)(http.HandlerFunc(c.Tiles)))
	rl := ratelimit.RateLimitMiddleware(ratelimit.NewRateLimiter(60, 20), httputil.ClientIP)
	r.Handle("GET /api/maps/view-map/{id}", rl(http.HandlerFunc(c.ViewMap)))
}
