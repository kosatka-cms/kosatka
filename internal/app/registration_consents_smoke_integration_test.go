//go:build dbintegration

package app

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestRegistrationConsents - a consent set in the account settings: the
// sign-up form asks it; sent without it, no account; with it, the account
// and the record of the consent (its version, the form, an address),
// shown on the administrator's form of the user. A document address that
// can't be one isn't saved.
func TestRegistrationConsents(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		s.signIn()
		one := func(q string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(q), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			return n
		}

		if where, ok := s.submit("/admin/config/account", "/admin/config/account", url.Values{"registration_mode": {"visitors"},
			"consent_0_label": {"I give my [consent to the processing of personal data]"}, "consent_0_url": {"/consent"},
			"consent_0_required": {"1"}, "consent_0_version": {"2"}}); !ok || !strings.Contains(where, "saved=1") {
			t.Fatalf("saving the consent: %q", where)
		}
		_, settings := s.get("/admin/config/account")
		m := regexp.MustCompile(`name="consent_0_id" value="([a-z0-9]+)"`).FindStringSubmatch(settings)
		if m == nil {
			t.Fatal("the consent isn't on the settings page")
		}
		id := m[1]

		v := s.visitor()
		_, page := v.get("/user/register")
		for _, want := range []string{`name="consents" value="` + id + `"`, `<a href="/consent" target="_blank" rel="noopener">consent to the processing of personal data</a>`} {
			if !strings.Contains(page, want) {
				t.Errorf("the sign-up form has no %s", want)
			}
		}
		form := url.Values{"username": {"Flask"}, "email": {"flask@example.com"}, "password": {memberPassword}, "password_confirm": {memberPassword},
			"csrf_token": {v.csrf("/user/register")}}
		code, _, body := v.postRead("/user/register", form)
		if code != http.StatusOK || !strings.Contains(body, "Tick the consents marked as required") {
			t.Errorf("without the consent: %d", code)
		}
		if n := one(`SELECT COUNT(*) FROM users WHERE username = 'Flask'`); n != 0 {
			t.Fatal("an account without the required consent")
		}

		form.Set("consents", id)
		if code, where, _ := v.postRead("/user/register", form); code != http.StatusFound || where != "/me" {
			t.Fatalf("with the consent: %d → %q", code, where)
		}
		uid := one(`SELECT id FROM users WHERE username = 'Flask'`)
		if n := one(`SELECT COUNT(*) FROM user_consents WHERE user_id = ? AND consent_id = ? AND version = 2 AND source = 'register' AND ip <> ''
			AND label = 'I give my consent to the processing of personal data' AND url = '/consent'`, uid, id); n != 1 {
			t.Errorf("the consent's record: %d", n)
		}
		if _, form := s.get("/user/" + strconv.Itoa(uid) + "/edit"); !strings.Contains(form, "Consents given") || !strings.Contains(form, "Registration form") {
			t.Error("the administrator's form of the user doesn't list the consent")
		}

		where, ok := s.submit("/admin/config/account", "/admin/config/account", url.Values{"consent_0_url": {"//evil.example"}})
		if !ok || !strings.Contains(where, "consent_url=") {
			t.Errorf("a host-relative document address: %q", where)
		}
		if _, settings := s.get("/admin/config/account"); !strings.Contains(settings, `name="consent_0_url" value="/consent"`) {
			t.Error("the refused address was saved")
		}
	})
}
