package webhooks

import (
	"slices"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The events a webhook is told of (Webhook.Events): the content's - its
// changes' kinds (modulekit.ContentChange) - and the comments'.
const (
	EventContentCreated     = "content.created"
	EventContentUpdated     = "content.updated"
	EventContentPublished   = "content.published"
	EventContentUnpublished = "content.unpublished"
	EventContentDeleted     = "content.deleted"
	EventContentRestored    = "content.restored"
	EventCommentPublished   = "comment.published"
	EventCommentUpdated     = "comment.updated"
	EventCommentUnpublished = "comment.unpublished"
	EventCommentDeleted     = "comment.deleted"
	// EventPing - the request of the webhook page's test: no event of the
	// site's, every webhook may get it.
	EventPing = "ping"
)

// EventDef - an event as the webhook's form offers it: its name, label
// and what it means (translation sources), its group (content,
// comments).
type EventDef struct {
	Name, Label, Help, Group string
}

// The groups of events on the form.
const (
	groupContent  = "content"
	groupComments = "comments"
)

// Events - the events a webhook may be told of, in the form's order.
var Events = []EventDef{
	{EventContentCreated, i18n.N("Created"), i18n.N("Content created, whatever its status: a draft too. Created published, it is \"Published\" too, right after."), groupContent},
	{EventContentPublished, i18n.N("Published"), i18n.N("Content became public: created so, or published later - by its form, the bulk actions, the schedule."), groupContent},
	{EventContentUpdated, i18n.N("Updated"), i18n.N("A save that left the content public, or not public, as it was."), groupContent},
	{EventContentUnpublished, i18n.N("Unpublished"), i18n.N("Public content stopped being public: unpublished, or sent to moderation."), groupContent},
	{EventContentDeleted, i18n.N("Deleted"), i18n.N("Content put in the trash, or deleted for good when it wasn't there."), groupContent},
	{EventContentRestored, i18n.N("Restored"), i18n.N("Content taken out of the trash."), groupContent},
	{EventCommentPublished, i18n.N("Comment published"), i18n.N("A comment posted published, or approved later."), groupComments},
	{EventCommentUpdated, i18n.N("Comment updated"), i18n.N("A published comment's text changed, and it stays published."), groupComments},
	{EventCommentUnpublished, i18n.N("Comment unpublished"), i18n.N("A published comment stopped being shown: sent back to approval, or marked as spam."), groupComments},
	{EventCommentDeleted, i18n.N("Comment deleted"), i18n.N("A comment deleted (its replies go with it, untold)."), groupComments},
}

// knownEvent - whether name is one of Events.
func knownEvent(name string) bool {
	return slices.ContainsFunc(Events, func(e EventDef) bool { return e.Name == name })
}

// eventLabel - the event's label (a translation source): name for one
// not on the form (ping).
func eventLabel(name string) string {
	if i := slices.IndexFunc(Events, func(e EventDef) bool { return e.Name == name }); i >= 0 {
		return Events[i].Label
	}
	if name == EventPing {
		return i18n.N("Test")
	}
	return name
}
