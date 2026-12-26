//go:build dbintegration

package database_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestUserConsentRepository - the consents a user gave kept as given
// (the text in full, an IPv6 address), the latest first, each user's
// own; a deleted user takes theirs along.
func TestUserConsentRepository(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		seedRow(t, db, `INSERT INTO users (id, username, slug, password_hash) VALUES (2, 'bob', 'bob', '')`)
		repo := database.NewUserConsentRepository(db.DB)
		at := time.Now().UTC().Truncate(time.Second)
		long := strings.Repeat("Я даю согласие ", 60)

		if got, err := repo.ByUser(ctx, 1); err != nil || len(got) != 0 {
			t.Fatalf("none at first: %+v %v", got, err)
		}
		if err := repo.Add(ctx, nil); err != nil {
			t.Fatalf("nothing to add: %v", err)
		}
		if err := repo.Add(ctx, []entity.UserConsent{
			{UserID: 1, ConsentID: "pd", Version: 2, Label: long, URL: "/consent", Source: entity.ConsentSourceRegister, IP: "2001:db8::1", AcceptedAt: at.Add(-time.Hour)},
			{UserID: 1, ConsentID: "news", Version: 1, Label: "Send me the newsletter", Source: "oauth:google", IP: "192.0.2.1", AcceptedAt: at},
		}); err != nil {
			t.Fatal(err)
		}
		if err := repo.Add(ctx, []entity.UserConsent{{UserID: 2, ConsentID: "pd", Version: 3, Label: "Consent", AcceptedAt: at}}); err != nil {
			t.Fatal(err)
		}
		got, err := repo.ByUser(ctx, 1)
		if err != nil || len(got) != 2 {
			t.Fatalf("user 1: %+v %v", got, err)
		}
		if got[0].ConsentID != "news" || got[0].Source != "oauth:google" || !got[0].AcceptedAt.Equal(at) {
			t.Errorf("the latest first: %+v", got[0])
		}
		if c := got[1]; c.ID == 0 || c.UserID != 1 || c.Version != 2 || c.Label != long || c.URL != "/consent" || c.IP != "2001:db8::1" ||
			c.Source != entity.ConsentSourceRegister || !c.AcceptedAt.Equal(at.Add(-time.Hour)) {
			t.Errorf("kept as given: %+v", c)
		}
		if _, err := db.DB.Exec(`DELETE FROM users WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.ByUser(ctx, 2); len(got) != 0 {
			t.Errorf("a deleted user's left behind: %+v", got)
		}
		if got, _ := repo.ByUser(ctx, 1); len(got) != 2 {
			t.Errorf("another user's gone with them: %+v", got)
		}
	})
}
