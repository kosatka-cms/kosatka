package webhooks

import (
	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// Wire - the module's webhooks: the site's changes queued for them (the
// core's content and comment hooks), sent by its job, its page; its
// actions in the action log.
func Wire(d modulekit.Deps) modulekit.Parts {
	logger := d.Logger.With("component", "webhooks")
	service := NewService(NewRepo(d.DB), d.Content, d.Nodes, d.Users, logger)
	registerActions()
	modulekit.OnContentChanged(manifest.Name, service.ContentChanged)
	d.Comments.OnCommentPosted(manifest.Name, service.CommentPublished)
	d.Comments.OnCommentUpdated(manifest.Name, service.CommentUpdated)
	d.Comments.OnCommentUnpublished(manifest.Name, service.CommentUnpublished)
	d.Comments.OnCommentDeleted(manifest.Name, service.CommentDeleted)
	for _, j := range service.Jobs() {
		modulekit.AddJob(manifest.Name, j)
	}
	c := NewController(modulekit.NewBaseController(d.Base), service, d.ContentTypes)
	return modulekit.Parts{Routes: func(r modulekit.Routes) { RegisterRoutes(r.Mux, c, r.AdminOnly) }}
}
