package service

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// The kinds of a content item's change (ContentChange.Kind) its listeners
// (RegisterContentChanged) are told of.
const (
	// ContentCreated - the item was created, whatever its status; one
	// created public is ContentPublished too, told right after.
	ContentCreated = "created"
	// ContentUpdated - a save that left the item public, or not public,
	// as it was.
	ContentUpdated = "updated"
	// ContentPublished - the item became public (published and not on
	// moderation): created so, or saved so - by its form, the bulk
	// actions, the schedule.
	ContentPublished = "published"
	// ContentUnpublished - a save made the item stop being public.
	ContentUnpublished = "unpublished"
	// ContentDeleted - the item left the site: put in the trash, or
	// deleted for good when it wasn't there (deleting it from the trash
	// later tells nothing more).
	ContentDeleted = "deleted"
	// ContentRestored - the item was taken out of the trash.
	ContentRestored = "restored"
)

// ContentChange - a change of a content item: its Kind, the item after
// it (Node; for ContentDeleted - as it was before) and, for a save of an
// existing item (ContentUpdated, ContentPublished, ContentUnpublished),
// the item before it (Before; nil otherwise).
type ContentChange struct {
	Kind   string
	Node   entity.Node
	Before *entity.Node
}

// contentChangedHooks - what runs on a content item's change
// (RegisterContentChanged): the modules', by module.
var (
	contentChangedMu    sync.Mutex
	contentChangedHooks []contentChangedHook
)

type contentChangedHook struct {
	module string
	fn     func(ctx context.Context, c ContentChange) error
}

// RegisterContentChanged registers fn, called on every change of a
// content item (ContentChange) while module is enabled ("" - always):
// the saves of the content types' items (their form, the bulk actions,
// the schedule), the saves of the modules' types' items the modules tell
// of (RecordNodeCreated, RecordNodeSaved), the trash and deleting. The
// core's saves (NodeRevisionService) run the hooks in their transaction.
// A hook's error is logged; the change stands.
func RegisterContentChanged(module string, fn func(ctx context.Context, c ContentChange) error) {
	contentChangedMu.Lock()
	defer contentChangedMu.Unlock()
	contentChangedHooks = append(contentChangedHooks, contentChangedHook{module: module, fn: fn})
}

// ResetContentChanged drops the hooks RegisterContentChanged added (the
// modules' hooks are registered again with each wiring).
func ResetContentChanged() {
	contentChangedMu.Lock()
	defer contentChangedMu.Unlock()
	contentChangedHooks = nil
}

// tellContentChanged runs the RegisterContentChanged hooks for c; a
// hook's error goes to logger (nil - the default one).
func tellContentChanged(ctx context.Context, logger *slog.Logger, c ContentChange) {
	if logger == nil {
		logger = slog.Default()
	}
	contentChangedMu.Lock()
	hooks := slices.Clone(contentChangedHooks)
	contentChangedMu.Unlock()
	for _, h := range hooks {
		if h.module != "" && !ModuleEnabled(h.module) {
			continue
		}
		LogFallback(logger, h.fn(ctx, c), "error telling of a content change", "nid", c.Node.ID, "kind", c.Kind, "module", h.module)
	}
}

// TellNodeCreated tells the content's listeners (RegisterContentChanged)
// that n was created - and published, when it is public.
func TellNodeCreated(ctx context.Context, logger *slog.Logger, n entity.Node) {
	tellContentChanged(ctx, logger, ContentChange{Kind: ContentCreated, Node: n})
	if n.IsPublic() {
		tellContentChanged(ctx, logger, ContentChange{Kind: ContentPublished, Node: n})
	}
}

// TellNodeSaved tells the content's listeners what a save did to the
// node (before and after it): made it public, made it stop being public,
// or neither.
func TellNodeSaved(ctx context.Context, logger *slog.Logger, before, after entity.Node) {
	kind := ContentUpdated
	switch {
	case !before.IsPublic() && after.IsPublic():
		kind = ContentPublished
	case before.IsPublic() && !after.IsPublic():
		kind = ContentUnpublished
	}
	tellContentChanged(ctx, logger, ContentChange{Kind: kind, Node: after, Before: &before})
}
