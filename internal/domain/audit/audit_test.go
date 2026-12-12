package audit

import (
	"context"
	"testing"
)

// capture listens to the recorded actions for the test.
func capture(t *testing.T) *[]Event {
	t.Helper()
	ResetListeners()
	t.Cleanup(ResetListeners)
	var got []Event
	OnAction(func(_ context.Context, e Event) { got = append(got, e) })
	return &got
}

// TestRecord - without a listener nothing happens; a listener gets the
// action with who did it (the context's actor, the user set later
// keeping the address) and when.
func TestRecord(t *testing.T) {
	ResetListeners()
	Record(context.Background(), Action{Type: NodeDelete}) // no listener: nothing
	got := capture(t)
	ctx := WithUser(WithActor(context.Background(), Actor{IP: "203.0.113.5"}), 7)
	Record(ctx, Action{Type: NodeDelete, Object: Object{Kind: KindNode, ID: "3", Label: "Post"}})
	if len(*got) != 1 {
		t.Fatalf("events: %+v", *got)
	}
	e := (*got)[0]
	if e.Actor != (Actor{UserID: 7, IP: "203.0.113.5"}) || e.Object.Label != "Post" || e.At.IsZero() {
		t.Errorf("event: %+v", e)
	}
	if a := ActorFrom(context.Background()); a != (Actor{}) {
		t.Errorf("no actor: %+v", a)
	}
}

// TestRecordByTheSite - a background job's action is the site's own and
// says why (WithReason, after the action's own changes, which stay as
// they were); a user acting later in its context isn't the site.
func TestRecordByTheSite(t *testing.T) {
	got := capture(t)
	ctx := WithReason(WithActor(context.Background(), Actor{System: true}), "30 days in the trash")
	own := make([]Change, 1, 4)
	own[0] = Change{Field: "Author", From: "ann", To: "bob"}
	Record(ctx, Action{Type: NodeDelete})
	Record(ctx, Action{Type: NodeAuthor, Changes: own})
	if len(*got) != 2 {
		t.Fatalf("events: %+v", *got)
	}
	reason := Change{Field: "Reason", To: "30 days in the trash"}
	if e := (*got)[0]; e.Actor != (Actor{System: true}) || len(e.Changes) != 1 || e.Changes[0] != reason {
		t.Errorf("the site's action: %+v", e)
	}
	if e := (*got)[1]; len(e.Changes) != 2 || e.Changes[0] != own[0] || e.Changes[1] != reason {
		t.Errorf("with its own changes: %+v", e)
	}
	if rest := own[:2]; rest[1] != (Change{}) {
		t.Errorf("the caller's changes written over: %+v", rest)
	}
	if a := ActorFrom(WithUser(ctx, 7)); a != (Actor{UserID: 7}) {
		t.Errorf("a user after the site: %+v", a)
	}
}

// TestCoreTypes - every core action type is in a registered group and
// has a label and a tone.
func TestCoreTypes(t *testing.T) {
	groups := map[string]bool{}
	for _, g := range Groups() {
		groups[g.Name] = true
	}
	for _, name := range []string{NodeCreate, NodeDelete, NodePublish, NodeUnpublish, NodeAuthor, NodeAddress, CommentDelete, CommentApprove, CommentSpam,
		UserCreate, UserBlock, UserUnblock, UserActivate, UserDelete, UserRole, TwoFactorOn, TwoFactorOff, TwoFactorReset,
		RoleCreate, RoleDelete, RoleRename, RolePermissions,
		SettingsSave, ModuleEnable, ModuleDisable, ModuleUninstall, Login, LoginFailed} {
		tp, ok := TypeOf(name)
		if !ok || !groups[tp.Group] || tp.Label == "" || tp.Tone == "" {
			t.Errorf("%s: %+v %v", name, tp, ok)
		}
	}
}
