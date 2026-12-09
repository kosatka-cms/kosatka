package service

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// told - the content changes a test's hook was told of, "kind:nid" each.
type told []string

// listen registers a hook ("" - always) keeping what it is told of in
// *into; the hooks are dropped when the test ends.
func listen(t *testing.T, module string, into *told) {
	t.Helper()
	RegisterContentChanged(module, func(_ context.Context, c ContentChange) error {
		*into = append(*into, c.Kind+":"+strconv.Itoa(c.Node.ID))
		return nil
	})
	t.Cleanup(ResetContentChanged)
}

// TestTellNodeSaved - a save is told as one change: published when the
// node became public (published and not on moderation), unpublished when
// it stopped being, updated otherwise; Before is the node before it.
func TestTellNodeSaved(t *testing.T) {
	public := entity.Node{ID: 1, Status: 1}
	draft := entity.Node{ID: 1}
	moderated := entity.Node{ID: 1, Status: 1, OnModeration: 1}
	for _, c := range []struct {
		name          string
		before, after entity.Node
		want          string
	}{
		{"draft published", draft, public, ContentPublished},
		{"moderation passed", moderated, public, ContentPublished},
		{"public unpublished", public, draft, ContentUnpublished},
		{"public sent to moderation", public, moderated, ContentUnpublished},
		{"public edited", public, public, ContentUpdated},
		{"draft edited", draft, draft, ContentUpdated},
		{"draft to moderation", draft, moderated, ContentUpdated},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []ContentChange
			RegisterContentChanged("", func(_ context.Context, ch ContentChange) error {
				got = append(got, ch)
				return nil
			})
			t.Cleanup(ResetContentChanged)
			c.before.Title, c.after.Title = "Before", "After"
			TellNodeSaved(context.Background(), nil, c.before, c.after)
			if len(got) != 1 || got[0].Kind != c.want || got[0].Node.Title != "After" || got[0].Before == nil || got[0].Before.Title != "Before" {
				t.Fatalf("told %+v, want one %q with the node before and after", got, c.want)
			}
		})
	}
}

// TestTellNodeCreated - a created node is told as created; one created
// public as published too, right after; neither has a node before.
func TestTellNodeCreated(t *testing.T) {
	var got []ContentChange
	RegisterContentChanged("", func(_ context.Context, ch ContentChange) error {
		got = append(got, ch)
		return nil
	})
	t.Cleanup(ResetContentChanged)
	ctx := context.Background()

	TellNodeCreated(ctx, nil, entity.Node{ID: 1})
	TellNodeCreated(ctx, nil, entity.Node{ID: 2, Status: 1, OnModeration: 1})
	TellNodeCreated(ctx, nil, entity.Node{ID: 3, Status: 1})
	var kinds []string
	for _, ch := range got {
		if ch.Before != nil {
			t.Errorf("%s of %d: a node before", ch.Kind, ch.Node.ID)
		}
		kinds = append(kinds, ch.Kind+":"+strconv.Itoa(ch.Node.ID))
	}
	if want := "created:1 created:2 created:3 published:3"; strings.Join(kinds, " ") != want {
		t.Errorf("told %v, want %s", kinds, want)
	}
}

// TestContentChangedHooks - a disabled module's hook isn't run; a hook's
// error is logged and the next hook still runs; the hooks are dropped by
// ResetContentChanged.
func TestContentChangedHooks(t *testing.T) {
	SetModules(map[string]bool{"events_test_off": false, "events_test_on": true})
	t.Cleanup(func() { SetModules(map[string]bool{"events_test_off": true}) })
	var off, on, always told
	RegisterContentChanged("events_test_on", func(context.Context, ContentChange) error { return errors.New("hook failed") })
	listen(t, "events_test_off", &off)
	listen(t, "events_test_on", &on)
	listen(t, "", &always)

	var logs strings.Builder
	TellNodeSaved(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)), entity.Node{ID: 4}, entity.Node{ID: 4})
	if len(off) != 0 || len(on) != 1 || len(always) != 1 {
		t.Errorf("told: disabled %v, enabled %v, always %v", off, on, always)
	}
	if !strings.Contains(logs.String(), "hook failed") || !strings.Contains(logs.String(), "kind=updated") {
		t.Errorf("the failed hook isn't logged: %s", logs.String())
	}

	ResetContentChanged()
	TellNodeSaved(context.Background(), nil, entity.Node{ID: 4}, entity.Node{ID: 4})
	if len(always) != 1 {
		t.Errorf("told after the reset: %v", always)
	}
}
