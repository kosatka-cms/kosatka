//go:build dbintegration

package contentapi

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// The tokens and the settings on the database: a token found by its hash
// only, its use kept once an hour, gone with its account (its maker's
// gone - kept, by nobody); the settings the defaults until saved, the
// fields not given as saved. And through the service, on the site's
// accounts: made, read, revoked.
func TestRepository(t *testing.T) {
	testkit.SchemaDB(t, func(t *testing.T, db testkit.DB) {
		ctx := context.Background()
		for _, u := range []string{
			`INSERT INTO users (id, username, slug, password_hash, status) VALUES (1, 'admin', 'users/admin', '', 1)`,
			`INSERT INTO users (id, username, slug, password_hash, status) VALUES (2, 'reader', 'users/reader', '', 1)`,
		} {
			if _, err := db.DB.Exec(u); err != nil {
				t.Fatal(err)
			}
		}
		repo := NewRepo(db.DB)
		created := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		expires := created.AddDate(0, 0, 30)
		id, err := repo.AddToken(ctx, Token{Label: "App", Prefix: "kapi_01234567", UserID: 2, RateLimit: 600, CreatedBy: 1, CreatedAt: created, ExpiresAt: &expires}, tokenHash("kapi_secret"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := repo.TokenByHash(ctx, tokenHash("kapi_secret"))
		if err != nil || got.ID != id || got.Label != "App" || got.UserID != 2 || got.CreatedBy != 1 || got.RateLimit != 600 ||
			got.ExpiresAt == nil || !got.ExpiresAt.Equal(expires) || got.LastUsedAt != nil || !got.CreatedAt.Equal(created) {
			t.Errorf("by hash: %+v %v", got, err)
		}
		if _, err := repo.TokenByHash(ctx, tokenHash("kapi_other")); !modulekit.IsNotFound(err) {
			t.Errorf("another hash: %v, want not found", err)
		}
		if _, err := repo.AddToken(ctx, Token{Label: "Twin", Prefix: "kapi_01234567", UserID: 2, CreatedAt: created}, tokenHash("kapi_secret")); err == nil {
			t.Error("a second token of the same hash added")
		}

		// Its use: kept, then not again within the hour.
		used := created.Add(time.Minute)
		for _, at := range []time.Time{used, used.Add(30 * time.Minute)} {
			if err := repo.TouchToken(ctx, id, at); err != nil {
				t.Fatal(err)
			}
		}
		if got, _ := repo.TokenByID(ctx, id); got.LastUsedAt == nil || !got.LastUsedAt.Equal(used) {
			t.Errorf("last used %v, want %v", got.LastUsedAt, used)
		}

		// Its maker deleted: kept, by nobody; its account deleted: gone.
		if _, err := db.DB.Exec(`DELETE FROM users WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.TokenByID(ctx, id); err != nil || got.CreatedBy != 0 {
			t.Errorf("its maker deleted: %+v %v", got, err)
		}
		if _, err := db.DB.Exec(`DELETE FROM users WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
		if tokens, err := repo.Tokens(ctx); err != nil || len(tokens) != 0 {
			t.Errorf("its account deleted: %+v %v", tokens, err)
		}

		// The settings.
		if s, err := repo.Settings(ctx); err != nil || !reflect.DeepEqual(s, DefaultSettings()) {
			t.Errorf("defaults: %+v %v", s, err)
		}
		want := Settings{GuestRead: true, TokenRate: 1000, GuestRate: 5, Exclude: map[string][]string{"film": {"cast", "budget"}, "quote": {"said"}}}
		for range 2 { // created, then updated
			if err := repo.SaveSettings(ctx, want); err != nil {
				t.Fatal(err)
			}
		}
		if s, err := repo.Settings(ctx); err != nil || !reflect.DeepEqual(s, want) {
			t.Errorf("saved: %+v %v", s, err)
		}
		want.Exclude = nil
		if err := repo.SaveSettings(ctx, want); err != nil {
			t.Fatal(err)
		}
		if s, _ := repo.Settings(ctx); s.Exclude != nil {
			t.Errorf("none excluded: %v", s.Exclude)
		}

		// Through the service, on the site's accounts.
		if _, err := db.DB.Exec(`INSERT INTO users (id, username, slug, password_hash, status) VALUES (3, 'app', 'users/app', '', 1)`); err != nil {
			t.Fatal(err)
		}
		svc := NewService(repo, testkit.Deps(db).Users, fakeAuth{}, testkit.Logger())
		raw, token, err := svc.CreateToken(ctx, NewToken{Label: "Site", UserID: 3, Unpublished: true}, &modulekit.User{ID: 3})
		if err != nil {
			t.Fatal(err)
		}
		if got, user, err := svc.Authenticate(ctx, raw); err != nil || got.ID != token.ID || user.Username != "app" || got.ExpiresAt != nil || !got.Unpublished {
			t.Errorf("authenticate: %+v %+v %v", got, user, err)
		}
		if got, _ := repo.TokenByID(ctx, token.ID); got.LastUsedAt == nil {
			t.Error("its use not kept")
		}
		if _, err := svc.RevokeToken(ctx, token.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("revoked: %v, want ErrInvalidToken", err)
		}
	})
}
