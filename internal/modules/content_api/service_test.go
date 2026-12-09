package contentapi

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// A token made: kapi_ and 48 hex digits, its first 13 characters to tell
// it by, only its hash kept; its term from now; what isn't one to make -
// why.
func TestCreateToken(t *testing.T) {
	st := newMemStore()
	svc := NewService(st, testUsers, fakeAuth{}, testkit.Logger())
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	raw, token, err := svc.CreateToken(ctx, NewToken{Label: "  Mobile app ", UserID: 3, Days: 30, RateLimit: 600}, testUser(4))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^kapi_[0-9a-f]{48}$`).MatchString(raw) {
		t.Errorf("token %q: not kapi_ and 48 hex digits", raw)
	}
	if token.Prefix != raw[:13] || token.Label != "Mobile app" || token.UserID != 3 || token.CreatedBy != 4 || token.RateLimit != 600 {
		t.Errorf("token: %+v", token)
	}
	if token.ExpiresAt == nil || !token.ExpiresAt.Equal(now.AddDate(0, 0, 30)) {
		t.Errorf("expires %v, want in 30 days", token.ExpiresAt)
	}
	if _, kept := st.hashes[tokenHash(raw)]; !kept || len(st.hashes) != 1 {
		t.Errorf("hashes kept: %v", st.hashes)
	}
	for hash := range st.hashes {
		if hash == raw {
			t.Error("the token itself kept")
		}
	}
	if _, forGood, _ := svc.CreateToken(ctx, NewToken{Label: "CI", UserID: 3}, testUser(4)); forGood.ExpiresAt != nil {
		t.Errorf("a token for good expires %v", forGood.ExpiresAt)
	}
	for _, tc := range []struct {
		t    NewToken
		want error
	}{
		{NewToken{Label: " ", UserID: 3}, ErrTokenLabel},
		{NewToken{Label: string(make([]rune, 256)), UserID: 3}, ErrTokenLabel},
		{NewToken{Label: "x", UserID: 99}, ErrTokenUser},
		{NewToken{Label: "x", UserID: 5}, ErrTokenUser},
		{NewToken{Label: "x", UserID: 3, Days: -1}, ErrTokenExpiry},
		{NewToken{Label: "x", UserID: 3, Days: MaxTokenDays + 1}, ErrTokenExpiry},
		{NewToken{Label: "x", UserID: 3, RateLimit: -1}, ErrTokenRate},
		{NewToken{Label: "x", UserID: 3, RateLimit: MaxRate + 1}, ErrTokenRate},
	} {
		if _, _, err := svc.CreateToken(ctx, tc.t, testUser(4)); !errors.Is(err, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.t, err, tc.want)
		}
	}
}

// A token reads as its account while it works: not one of ours, unknown,
// expired, its account blocked or gone - invalid. Its use is kept once an
// hour.
func TestAuthenticate(t *testing.T) {
	st := newMemStore()
	svc := NewService(st, testUsers, fakeAuth{}, testkit.Logger())
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	raw, token, err := svc.CreateToken(ctx, NewToken{Label: "App", UserID: 3, Days: 30}, testUser(4))
	if err != nil {
		t.Fatal(err)
	}
	got, user, err := svc.Authenticate(ctx, raw)
	if err != nil || got.ID != token.ID || user == nil || user.ID != 3 {
		t.Fatalf("Authenticate: %+v %+v %v", got, user, err)
	}
	now = now.Add(30 * time.Minute)
	if _, _, err := svc.Authenticate(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if len(st.touched) != 1 {
		t.Errorf("use kept %d times within the hour, want once", len(st.touched))
	}
	now = now.Add(time.Hour)
	if _, _, err := svc.Authenticate(ctx, raw); err != nil || len(st.touched) != 2 {
		t.Errorf("an hour later: %v, use kept %d times, want twice", err, len(st.touched))
	}

	blockedRaw, _, err := svc.CreateToken(ctx, NewToken{Label: "Blocked later", UserID: 4}, testUser(4))
	if err != nil {
		t.Fatal(err)
	}
	// The editor's account blocked since.
	svc.users = fakeUsers{3: testUsers[3], 4: {ID: 4, Username: "editor", Status: 0}}
	for what, raw := range map[string]string{
		"unknown":             "kapi_" + "0123456789abcdef0123456789abcdef0123456789abcdef",
		"its account blocked": blockedRaw,
	} {
		if _, _, err := svc.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: %v, want ErrInvalidToken", what, err)
		}
	}
	svc.users = fakeUsers{}
	if _, _, err := svc.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("its account gone: %v, want ErrInvalidToken", err)
	}
	svc.users = testUsers
	now = now.AddDate(0, 0, 30)
	if _, _, err := svc.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expired: %v, want ErrInvalidToken", err)
	}
}

// The Authorization header's token: Bearer in any case, one of ours.
func TestBearerToken(t *testing.T) {
	token := "kapi_" + "0123456789abcdef0123456789abcdef0123456789abcdef"
	for header, want := range map[string]bool{
		"Bearer " + token:         true,
		"bearer  " + token + "  ": true,
		"Basic " + token:          false,
		token:                     false,
		"Bearer kapi_123":         false,
		"Bearer ghp_" + token[5:]: false,
	} {
		got, ok := bearerToken(header)
		if ok != want || (ok && got != token) {
			t.Errorf("%q: %q %v, want %v", header, got, ok, want)
		}
	}
}

// The settings: the defaults until saved; a rate out of range isn't
// saved; saved - in effect at once.
func TestServiceSettings(t *testing.T) {
	st := newMemStore()
	svc := NewService(st, testUsers, fakeAuth{}, testkit.Logger())
	ctx := context.Background()
	s, err := svc.Settings(ctx)
	if err != nil || s.GuestRead || s.TokenRate != 120 || s.GuestRate != 60 {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	for _, bad := range []Settings{{TokenRate: 0, GuestRate: 60}, {TokenRate: 120, GuestRate: MaxRate + 1}} {
		if err := svc.SaveSettings(ctx, bad); !errors.Is(err, ErrSettingsRate) {
			t.Errorf("%+v: %v, want ErrSettingsRate", bad, err)
		}
	}
	want := Settings{GuestRead: true, TokenRate: 1000, GuestRate: 10, Exclude: map[string][]string{"film": {"cast"}}}
	if err := svc.SaveSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if s, _ := svc.Settings(ctx); !s.GuestRead || s.TokenRate != 1000 || !s.Excluded("film", "cast") || s.Excluded("film", "body") {
		t.Errorf("saved: %+v", s)
	}
}
