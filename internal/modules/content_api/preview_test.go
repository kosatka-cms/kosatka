package contentapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// A token reads as its maker, an account whose role they have too, or -
// an administrator's - any: never more than its maker sees.
func TestCreateTokenAccount(t *testing.T) {
	svc := NewService(newMemStore(), testUsers, fakeAuth{}, testkit.Logger())
	ctx := context.Background()
	for _, c := range []struct {
		maker   *modulekit.User
		account int
		want    error
	}{
		{testUser(4), 4, nil},             // their own
		{testUser(4), 3, nil},             // the reader has no role the editor hasn't
		{testUser(4), 6, ErrTokenAccount}, // the administrator's
		{testUser(3), 4, ErrTokenAccount}, // the editor's role isn't the reader's
		{testUser(6), 4, nil},             // full access: any
		{nil, 3, ErrTokenAccount},         // nobody
		{testUser(3), 5, ErrTokenUser},    // not an active account, whoever asks
	} {
		maker := "nobody"
		if c.maker != nil {
			maker = c.maker.Username
		}
		if _, _, err := svc.CreateToken(ctx, NewToken{Label: "App", UserID: c.account}, c.maker); !errors.Is(err, c.want) {
			t.Errorf("%s for %d: %v, want %v", maker, c.account, err, c.want)
		}
	}
}

// A token reading unpublished content reads it (the representation's
// Unpublished); one that doesn't, and a guest, don't.
func TestAPIUnpublishedOption(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, svc, content := testAPI(st)
	mux := apiMux(t, api)
	preview, _, err := svc.CreateToken(context.Background(), NewToken{Label: "Preview", UserID: 4, Unpublished: true}, testUser(4))
	if err != nil {
		t.Fatal(err)
	}
	for name, auth := range map[string]string{"guest": "", "token": "Bearer " + makeToken(t, svc, 4, 0), "preview": "Bearer " + preview} {
		get(t, mux, "/api/v1/content/7", auth)
		if content.last.Unpublished != (name == "preview") {
			t.Errorf("%s: Unpublished %v", name, content.last.Unpublished)
		}
	}
}

// A list in other statuses than published: only a token reading
// unpublished content, whose account may view it; status=any - every
// one; an unknown status - 400.
func TestAPIListStatus(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, svc, content := testAPI(st)
	content.total = 3
	mux := apiMux(t, api)
	preview := func(account int) string {
		raw, _, err := svc.CreateToken(context.Background(), NewToken{Label: "Preview", UserID: account, Unpublished: true}, testUser(6))
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + raw
	}
	editor, reader := preview(4), preview(3)

	for _, c := range []struct {
		name, auth, query, err string
		want                   []modulekit.ContentStatus
	}{
		{"a guest, published", "", "status=published", "", []modulekit.ContentStatus{modulekit.ContentStatusPublished}},
		{"a guest, drafts", "", "status=draft", "status: this token reads published content only", nil},
		{"a token not reading them", "Bearer " + makeToken(t, svc, 4, 0), "status=draft", "status: this token reads published content only", nil},
		{"an account that may not", reader, "status=draft", "status: the token's account may not view unpublished content", nil},
		{"the editor's preview", editor, "status=draft,moderation,draft", "",
			[]modulekit.ContentStatus{modulekit.ContentStatusDraft, modulekit.ContentStatusModeration}},
		{"any", editor, "status=any", "", modulekit.ContentStatuses},
		{"an unknown one", editor, "status=deleted", "status: published, draft, moderation or any", nil},
	} {
		content.query = nil
		a := get(t, mux, "/api/v1/content?"+c.query, c.auth)
		if c.err != "" {
			msg, _ := a.json["error"].(map[string]any)["message"].(string)
			if a.status != http.StatusBadRequest || !strings.HasPrefix(msg, c.err) || content.query != nil {
				t.Errorf("%s: %d %s, want 400 %q", c.name, a.status, a.body, c.err)
			}
			continue
		}
		if a.status != http.StatusOK || content.query == nil || !slices.Equal(content.query.Statuses, c.want) {
			t.Errorf("%s: %d, asked %+v, want %v", c.name, a.status, content.query, c.want)
		}
	}
}

// The page: a token reading unpublished content made with the switch on,
// marked in the list, recorded; one for an account with a role its maker
// hasn't - why it isn't made.
func TestAdminTokenUnpublished(t *testing.T) {
	actions := testkit.CaptureActions(t)
	st := newMemStore()
	c, _, cookies := testController(t, st, true)
	w := httptest.NewRecorder()
	c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens",
		url.Values{"label": {"Preview"}, "user_id": {"3"}, "user_name": {"reader"}, "unpublished": {"1"}}, cookies))
	if len(st.tokens) != 1 || !st.tokens[1].Unpublished {
		t.Fatalf("%d, tokens %+v", w.Code, st.tokens)
	}
	if changes := (*actions)[0].Changes; len(changes) != 2 || changes[1].Field != "Unpublished content" {
		t.Errorf("the action's changes: %+v", changes)
	}
	w = httptest.NewRecorder()
	c.Page(w, adminGet(manifest.AdminPath, cookies))
	if !strings.Contains(w.Body.String(), "unpublished too") {
		t.Error("the list doesn't mark the token reading unpublished content")
	}

	w = httptest.NewRecorder()
	c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"Editor's"}, "user_id": {"4"}, "user_name": {"editor"}, "unpublished": {"1"}}, cookies))
	if body := w.Body.String(); !strings.Contains(body, "it never sees more than you") || !strings.Contains(body, `id="token_unpublished" name="unpublished" value="1" class="form-check-input" checked`) || len(st.tokens) != 1 {
		t.Errorf("a token for an account with a role its maker hasn't: %d, tokens %v", w.Code, st.tokens)
	}
}
