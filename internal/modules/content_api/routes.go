package contentapi

import (
	"net/http"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// RegisterRoutes registers the API (open to all: its own checks) and the
// module's page behind admin (sign-in and the admin permission; the
// page checks its own).
func RegisterRoutes(r modulekit.Mux, api *API, c *Controller, admin func(http.Handler) http.Handler) {
	r.Handle("GET "+manifest.APIPath+"types", api.endpoint(api.Types))
	r.Handle("GET "+manifest.APIPath+"content", api.endpoint(api.List))
	r.Handle("GET "+manifest.APIPath+"content/by-path", api.endpoint(api.ContentByPath))
	r.Handle("GET "+manifest.APIPath+"content/{id}", api.endpoint(api.Content))
	r.Handle("GET "+manifest.APIPath+"openapi.json", api.endpoint(api.OpenAPI))
	r.Handle("GET "+manifest.APIPath+"vocabularies", api.endpoint(api.Vocabularies))
	r.Handle("GET "+manifest.APIPath+"vocabularies/{id}/terms", api.endpoint(api.Terms))
	r.Handle("GET "+manifest.APIPath+"terms/{id}", api.endpoint(api.Term))
	r.Handle("GET "+manifest.APIPath+"menus", api.endpoint(api.Menus))
	r.Handle("GET "+manifest.APIPath+"menus/{name}", api.endpoint(api.Menu))
	r.HandleFunc("OPTIONS "+manifest.APIPath, api.Preflight)
	// Any other address of the API: a JSON 404. GET only - a pattern of
	// every method would conflict with the site's own GET /; the API is
	// read-only, the site answers the other methods.
	r.HandleFunc("GET "+manifest.APIPath, api.NotFound)

	r.Handle("GET "+manifest.AdminPath, admin(http.HandlerFunc(c.Page)))
	r.Handle("GET "+manifest.AdminPath+"/reference", admin(http.HandlerFunc(c.Reference)))
	r.Handle("GET "+manifest.AdminPath+"/openapi.json", admin(http.HandlerFunc(c.OpenAPI)))
	r.Handle("POST "+manifest.AdminPath, admin(http.HandlerFunc(c.SaveSettings)))
	r.Handle("POST "+manifest.AdminPath+"/tokens", admin(http.HandlerFunc(c.CreateToken)))
	r.Handle("POST "+manifest.AdminPath+"/tokens/{id}/revoke", admin(http.HandlerFunc(c.RevokeToken)))
}
