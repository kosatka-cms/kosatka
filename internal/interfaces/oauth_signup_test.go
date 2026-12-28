package interfaces

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/sessions"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/sociallogin"
	"github.com/kosatka-cms/kosatka/internal/lib/oauth"
)

// TestPendingSignupCookie - the sign-up waiting for the consents rides in
// the session cookie without the provider's picture address: the
// callback's Set-Cookie headers stay small with a Google picture address
// of thousands of characters, and the consents page reads the sign-up
// back whole but for the picture.
func TestPendingSignupCookie(t *testing.T) {
	store := sessions.NewCookieStore([]byte(strings.Repeat("k", 64)))
	store.Options = &sessions.Options{Path: "/", MaxAge: 3600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	c := &OAuthController{store: store}

	// The callback: the sign-in's own keys gone (one save), the sign-up
	// kept (another).
	r := httptest.NewRequest(http.MethodGet, "/auth/google/callback", nil)
	w := httptest.NewRecorder()
	session, err := store.Get(r, entity.SessionName)
	if err != nil {
		t.Fatal(err)
	}
	session.Values["csrf_token"] = strings.Repeat("t", 43)
	if err := session.Save(r, w); err != nil {
		t.Fatal(err)
	}
	pending := &sociallogin.PendingSignup{
		Provider: entity.OAuthProviderGoogle,
		Profile: oauth.Profile{ProviderUserID: "104729384756102938475", Email: "ishmael@example.com", EmailVerified: true,
			DisplayName: "Ishmael", AvatarURL: "https://lh3.googleusercontent.com/a-/" + strings.Repeat("A", 2000) + "=s96-c"},
		Email: "ishmael@example.com", Destination: "/heroes", Timezone: "Europe/Paris", Since: time.Now(),
	}
	if err := c.savePendingSignup(w, r, pending); err != nil {
		t.Fatalf("keeping the sign-up: %v", err)
	}
	cookies := w.Header().Values("Set-Cookie")
	size := 0
	for _, v := range cookies {
		size += len("Set-Cookie: ") + len(v) + len("\r\n")
	}
	if len(cookies) != 2 || size > 2048 {
		t.Errorf("the callback's Set-Cookie headers: %d, %d bytes", len(cookies), size)
	}
	if pending.Profile.AvatarURL == "" {
		t.Error("the caller's sign-up lost its picture address")
	}

	// The consents page: the last cookie the browser kept.
	next := httptest.NewRequest(http.MethodGet, CompleteSignupPath, nil)
	next.Header.Set("Cookie", strings.SplitN(cookies[len(cookies)-1], ";", 2)[0])
	got := c.pendingSignup(next)
	if got == nil {
		t.Fatal("the consents page has no sign-up")
	}
	want := *pending
	want.Profile.AvatarURL = ""
	if got.Provider != want.Provider || got.Profile != want.Profile || got.Email != want.Email || got.Destination != want.Destination ||
		got.Timezone != want.Timezone || !got.Since.Equal(want.Since) {
		t.Errorf("the sign-up read back: %+v, want %+v", *got, want)
	}
}
