package contentapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// testController - the page on st, signed in as account 1 with the
// module's permission (allowed) or without it; its session's cookies.
func testController(t *testing.T, st *memStore, allowed bool) (*Controller, *Service, []*http.Cookie) {
	t.Helper()
	testkit.UseEngineRoot(t)
	store, cookies, _ := testkit.Session(t)
	deps := modulekit.BaseDeps{Templates: testkit.Templates(), Logger: testkit.Logger(), Store: store,
		Auth:  testkit.Auth{UserID: 1, Permissions: map[string]bool{manifest.PermAdminister: allowed}},
		Users: testkit.Users{Known: map[int]*modulekit.User{1: {ID: 1, Username: "admin"}}}}
	svc := NewService(st, testUsers, fakeAuth{}, testkit.Logger())
	api := NewAPI(svc, &fakeContent{}, fakeTypes{}, fakeAuth{}, testkit.Logger())
	return NewController(modulekit.NewBaseController(deps), svc, api, fakeTypes{}, testUsers), svc, cookies
}

// A token made: the page with it, once, never cached; the action
// recorded with its account; revoked - gone, recorded too.
func TestAdminTokens(t *testing.T) {
	actions := testkit.CaptureActions(t)
	st := newMemStore()
	c, _, cookies := testController(t, st, true)
	w := httptest.NewRecorder()
	c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"App"}, "user_id": {"3"}, "user_name": {"reader"}, "days": {"30"}}, cookies))
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if len(st.tokens) != 1 {
		t.Fatalf("tokens: %v", st.tokens)
	}
	token := st.tokens[1]
	if !strings.Contains(w.Body.String(), `value="`+token.Prefix) {
		t.Error("the token isn't on the page")
	}
	if token.ExpiresAt == nil {
		t.Error("a token for 30 days doesn't expire")
	}
	if len(*actions) != 1 || (*actions)[0].Type != ActionTokenCreate || (*actions)[0].Object.Label != "App" || (*actions)[0].Changes[0].To != "reader" {
		t.Errorf("actions: %+v", *actions)
	}

	r := testkit.PostForm(manifest.AdminPath+"/tokens/1/revoke", url.Values{}, cookies)
	r.SetPathValue("id", "1")
	w = httptest.NewRecorder()
	c.RevokeToken(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != manifest.AdminPath+"?success=revoked" || len(st.tokens) != 0 {
		t.Errorf("revoke: %d %s, tokens %v", w.Code, w.Header().Get("Location"), st.tokens)
	}
	if len(*actions) != 2 || (*actions)[1].Type != ActionTokenRevoke {
		t.Errorf("actions: %+v", *actions)
	}

	// Not made: the form as typed and why, nothing kept.
	w = httptest.NewRecorder()
	c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"Typed"}, "user_id": {"5"}, "user_name": {"gone-quiet"}}, cookies))
	if body := w.Body.String(); !strings.Contains(body, "Choose an active account for the token.") || !strings.Contains(body, `value="Typed"`) || len(st.tokens) != 0 {
		t.Errorf("a blocked account's token: %d, tokens %v", w.Code, st.tokens)
	}

	// The days: not a number of them - why, as typed; empty - until
	// revoked.
	for _, days := range []string{"0", "-3", "1.5", "3651"} {
		w = httptest.NewRecorder()
		c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"Typed"}, "user_id": {"3"}, "user_name": {"reader"}, "days": {days}}, cookies))
		if body := w.Body.String(); !strings.Contains(body, "A token works from 1 to 3650 days; empty - until revoked.") || !strings.Contains(body, `max="3650" value="`+days+`"`) || len(st.tokens) != 0 {
			t.Errorf("%q days: %d, tokens %v", days, w.Code, st.tokens)
		}
	}
	c.CreateToken(httptest.NewRecorder(), testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"CI"}, "user_id": {"3"}, "user_name": {"reader"}, "days": {" "}}, cookies))
	if len(st.tokens) != 1 {
		t.Fatalf("until revoked: tokens %v", st.tokens)
	}
	for _, token := range st.tokens {
		if token.ExpiresAt != nil {
			t.Errorf("a token until revoked expires %v", token.ExpiresAt)
		}
	}
}

// The settings saved: the rates, reading without a token, the fields
// ticked of the types there are (others dropped); a rate out of range -
// the page again with it, nothing saved.
func TestAdminSaveSettings(t *testing.T) {
	st := newMemStore()
	c, svc, cookies := testController(t, st, true)
	w := httptest.NewRecorder()
	c.SaveSettings(w, testkit.PostForm(manifest.AdminPath, url.Values{"guest_read": {"1"}, "token_rate": {"500"}, "guest_rate": {"30"},
		"exclude": {"film/cast", "quote/said", "film/facts", "ghost/field"}}, cookies))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != manifest.AdminPath+"?success=saved" {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Location"))
	}
	s, _ := svc.Settings(context.Background())
	if !s.GuestRead || s.TokenRate != 500 || s.GuestRate != 30 || len(s.Exclude) != 2 || !s.Excluded("film", "cast") || !s.Excluded("quote", "said") {
		t.Errorf("saved: %+v", s)
	}
	w = httptest.NewRecorder()
	c.SaveSettings(w, testkit.PostForm(manifest.AdminPath, url.Values{"token_rate": {"0"}, "guest_rate": {"30"}}, cookies))
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, "A rate must be from 1 to 100000 requests a minute.") || !strings.Contains(body, `name="token_rate" class="form-control admin-max-xs" min="1" max="100000" required value="0"`) {
		t.Errorf("a rate out of range: %d", w.Code)
	}
	if s, _ := svc.Settings(context.Background()); s.TokenRate != 500 {
		t.Errorf("saved anyway: %+v", s)
	}
}

// Without the module's permission: 403, nothing done.
func TestAdminNeedsPermission(t *testing.T) {
	st := newMemStore()
	c, _, cookies := testController(t, st, false)
	w := httptest.NewRecorder()
	c.CreateToken(w, testkit.PostForm(manifest.AdminPath+"/tokens", url.Values{"label": {"App"}, "user_id": {"3"}}, cookies))
	if w.Code != http.StatusForbidden || len(st.tokens) != 0 {
		t.Errorf("%d, tokens %v", w.Code, st.tokens)
	}
}
