package contentapi

import (
	"github.com/kosatka-cms/kosatka/modulekit"
)

// Wire - the module's tokens and settings, the API at /api/v1/ and the
// module's page; its actions in the action log.
func Wire(d modulekit.Deps) modulekit.Parts {
	logger := d.Logger.With("component", "content_api")
	service := NewService(NewRepo(d.DB), d.Users, d.Auth, logger)
	registerActions()
	api := NewAPI(service, d.Content, d.ContentTypes, d.Auth, logger)
	c := NewController(modulekit.NewBaseController(d.Base), service, api, d.ContentTypes, d.Users)
	return modulekit.Parts{Routes: func(r modulekit.Routes) { RegisterRoutes(r.Mux, api, c, r.AdminOnly) }}
}
