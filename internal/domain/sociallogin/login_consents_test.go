package sociallogin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/accounts"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/lib/oauth"
)

// stubConsentsOAuth - the consents the sign-ups gave.
type stubConsentsOAuth struct{ added []entity.UserConsent }

func (s *stubConsentsOAuth) Add(_ context.Context, consents []entity.UserConsent) error {
	s.added = append(s.added, consents...)
	return nil
}

func (s *stubConsentsOAuth) ByUser(context.Context, int) ([]entity.UserConsent, error) {
	return s.added, nil
}

// inlineUOW - a unit of work running its function as is.
type inlineUOW struct{ runs int }

func (u *inlineUOW) Do(ctx context.Context, f func(context.Context) error) error {
	u.runs++
	return f(ctx)
}

// TestSignupWithConsents - a site asking consents of a new account: the
// callback makes none and hands the sign-up to the consents page; without
// the required one no account; with it the account, its provider link and
// the consent in one transaction, then the sign-in; the same sign-up sent
// again signs in to that account; an old one, or one the settings no
// longer allow, is refused.
func TestSignupWithConsents(t *testing.T) {
	acc := &entity.AccountSettings{RegistrationMode: entity.RegistrationModeVisitors, RegistrationConsents: []entity.RegistrationConsent{
		{ID: "pd", Label: "I give my [consent]", URL: "/consent", Required: true, Version: 2},
		{ID: "news", Label: "Send me the newsletter", Version: 1},
	}}
	repo := &stubOAuthRepo{byProvider: map[string]*entity.UserOAuthIdentity{}}
	us := &stubUserServiceOAuth{users: map[int]*entity.User{}, byEmail: map[string]*entity.User{}, byName: map[string]*entity.User{}}
	auth := &stubAuthOAuth{}
	settings := &stubAccountSettingsOAuth{settings: acc}
	svc := NewService(&testRegistry{p: &mockOAuthProvider{
		name:    entity.OAuthProviderGoogle,
		profile: &oauth.Profile{ProviderUserID: "g-1", Email: "Tashtego@Example.com", EmailVerified: true, DisplayName: "Tashtego"},
	}}, repo, us, &stubRoleRepoOAuth{role: entity.Role{ID: 1}}, auth, settings, nil, nil, slog.New(slog.DiscardHandler))
	consents := &stubConsentsOAuth{}
	uow := &inlineUOW{}
	svc.SetRegistration(accounts.NewRegistrationService(accounts.RegistrationDeps{Users: us, Account: settings, UoW: uow,
		Consents: consents, Logger: slog.New(slog.DiscardHandler)}))
	req := func() (*httptest.ResponseRecorder, *http.Request) {
		return httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil)
	}

	w, r := req()
	result, err := svc.HandleCallback(context.Background(), w, r, entity.OAuthProviderGoogle, "c", "s", "s", "/heroes", "192.0.2.20", "Europe/Paris")
	if err != nil || result.Signup == nil {
		t.Fatalf("the callback: %+v, %v", result, err)
	}
	pending := *result.Signup
	if pending.Provider != entity.OAuthProviderGoogle || pending.Email != "tashtego@example.com" || pending.Destination != "/heroes" ||
		pending.Timezone != "Europe/Paris" || pending.Profile.ProviderUserID != "g-1" {
		t.Errorf("the pending sign-up: %+v", pending)
	}
	if len(us.users) != 0 || len(repo.created) != 0 || auth.loggedUserID != 0 {
		t.Fatalf("an account before the consents: users %d, links %d, signed in %d", len(us.users), len(repo.created), auth.loggedUserID)
	}

	w, r = req()
	if _, err := svc.CompleteSignup(context.Background(), w, r, pending, []string{"news"}, "192.0.2.21"); !errors.Is(err, ErrConsentsMissing) || len(us.users) != 0 {
		t.Fatalf("without the required consent: %v, users %d", err, len(us.users))
	}

	w, r = req()
	result, err = svc.CompleteSignup(context.Background(), w, r, pending, []string{"pd"}, "192.0.2.21")
	user := us.byEmail["tashtego@example.com"]
	if err != nil || result.RedirectTo != "/heroes" || user == nil || auth.loggedUserID != user.ID || user.Timezone != "Europe/Paris" {
		t.Fatalf("with the consent: %+v, %v, user %+v, signed in %d", result, err, user, auth.loggedUserID)
	}
	if len(repo.created) != 1 || repo.created[0].UserID != user.ID || repo.created[0].ProviderUserID != "g-1" {
		t.Errorf("the provider link: %+v", repo.created)
	}
	if uow.runs != 1 {
		t.Errorf("%d transactions, want one", uow.runs)
	}
	if len(consents.added) != 1 {
		t.Fatalf("the consents kept: %+v", consents.added)
	}
	if c := consents.added[0]; c.UserID != user.ID || c.ConsentID != "pd" || c.Version != 2 || c.Label != "I give my consent" ||
		c.Source != "oauth:google" || c.IP != "192.0.2.21" {
		t.Errorf("the record: %+v", c)
	}

	// Sent again (another tab): the account the first one made.
	auth.loggedUserID = 0
	w, r = req()
	if result, err := svc.CompleteSignup(context.Background(), w, r, pending, []string{"pd"}, "192.0.2.21"); err != nil ||
		result.RedirectTo != "/heroes" || auth.loggedUserID != user.ID || len(us.users) != 1 {
		t.Errorf("sent again: %+v, %v, users %d", result, err, len(us.users))
	}

	other := pending
	other.Profile.ProviderUserID, other.Email = "g-2", "flask@example.com"
	old := other
	old.Since = time.Now().Add(-PendingSignupTTL - time.Minute)
	w, r = req()
	if _, err := svc.CompleteSignup(context.Background(), w, r, old, []string{"pd"}, ""); !errors.Is(err, ErrSignupExpired) {
		t.Errorf("an old sign-up: %v", err)
	}
	settings.settings = &entity.AccountSettings{RegistrationMode: entity.RegistrationModeAdminOnly, RegistrationConsents: acc.RegistrationConsents}
	w, r = req()
	if _, err := svc.CompleteSignup(context.Background(), w, r, other, []string{"pd"}, ""); !errors.Is(err, ErrRegisterDisabled) || len(us.users) != 1 {
		t.Errorf("registration closed meanwhile: %v, users %d", err, len(us.users))
	}
}

// TestSignupWithConsentsRefusedFirst - a sign-up the settings refuse
// (no address where only confirmed ones sign in) is refused at the
// callback, before the consents are asked.
func TestSignupWithConsentsRefusedFirst(t *testing.T) {
	us := &stubUserServiceOAuth{users: map[int]*entity.User{}, byEmail: map[string]*entity.User{}, byName: map[string]*entity.User{}}
	svc := NewService(&testRegistry{p: &mockOAuthProvider{name: "vk", profile: &oauth.Profile{ProviderUserID: "vk-9", DisplayName: "Pip"}}},
		&stubOAuthRepo{byProvider: map[string]*entity.UserOAuthIdentity{}}, us, &stubRoleRepoOAuth{role: entity.Role{ID: 1}}, &stubAuthOAuth{},
		&stubAccountSettingsOAuth{settings: &entity.AccountSettings{RegistrationMode: entity.RegistrationModeVisitors, RequireEmailVerification: true,
			RegistrationConsents: []entity.RegistrationConsent{{ID: "pd", Label: "Consent", Required: true, Version: 1}}}},
		nil, nil, slog.New(slog.DiscardHandler))
	result, err := svc.HandleCallback(context.Background(), httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), "vk", "c", "s", "s", "", "", "")
	if !errors.Is(err, ErrEmailNeeded) || result != nil {
		t.Errorf("got %+v, %v", result, err)
	}
}
