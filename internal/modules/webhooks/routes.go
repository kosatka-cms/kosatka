package webhooks

import (
	"net/http"

	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// RegisterRoutes registers the module's pages behind admin (sign-in and
// the admin permission; the pages check their own).
func RegisterRoutes(r modulekit.Mux, c *Controller, admin func(http.Handler) http.Handler) {
	p := manifest.AdminPath
	r.Handle("GET "+p, admin(http.HandlerFunc(c.List)))
	r.Handle("GET "+p+"/new", admin(http.HandlerFunc(c.New)))
	r.Handle("POST "+p, admin(http.HandlerFunc(c.Create)))
	r.Handle("GET "+p+"/{id}", admin(http.HandlerFunc(c.Edit)))
	r.Handle("POST "+p+"/{id}", admin(http.HandlerFunc(c.Update)))
	r.Handle("POST "+p+"/{id}/delete", admin(http.HandlerFunc(c.Delete)))
	r.Handle("POST "+p+"/{id}/secret", admin(http.HandlerFunc(c.NewSecret)))
	r.Handle("POST "+p+"/{id}/test", admin(http.HandlerFunc(c.Test)))
	r.Handle("GET "+p+"/{id}/deliveries", admin(http.HandlerFunc(c.Deliveries)))
	r.Handle("POST "+p+"/{id}/deliveries/{delivery}/retry", admin(http.HandlerFunc(c.Retry)))
}
