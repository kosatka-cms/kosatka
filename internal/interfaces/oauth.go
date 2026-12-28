package interfaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/sessions"
	"github.com/kosatka-cms/kosatka/internal/domain/accounts"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/sociallogin"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

const (
	sessionKeyOAuthState       = "oauth_state"
	sessionKeyOAuthDestination = "oauth_destination"
	// sessionKeyOAuthTimezone - the browser's time zone the sign-in link
	// carried (?tz=, social_login.html), for a user the callback creates.
	sessionKeyOAuthTimezone = "oauth_timezone"
	// sessionKeyOAuthSignup - the sign-up waiting for the visitor's
	// consents (sociallogin.PendingSignup as JSON), for CompleteSignup.
	sessionKeyOAuthSignup = "oauth_signup"
)

// CompleteSignupPath - the page asking the consents of a new account a
// social network's sign-in makes.
const CompleteSignupPath = "/user/complete-signup"

// OAuthController serves the social sign-in: going to a provider, its
// callback, completing the profile it left unfilled and disconnecting a
// provider's account.
type OAuthController struct {
	*BaseController
	oauthService    *sociallogin.Service
	userService     service.UserService
	templateService service.TemplateService
	store           *sessions.CookieStore
	logger          *slog.Logger
}

// NewOAuthController creates an OAuthController on the social sign-in
// service, the users, the templates and the session store.
func NewOAuthController(
	base *BaseController,
	oauthService *sociallogin.Service,
	userService service.UserService,
	templateService service.TemplateService,
	store *sessions.CookieStore,
	logger *slog.Logger,
) *OAuthController {
	return &OAuthController{
		BaseController:  base,
		oauthService:    oauthService,
		userService:     userService,
		templateService: templateService,
		store:           store,
		logger:          logger.With("component", "oauth.handler"),
	}
}

// OAuthStart handles GET /auth/{provider}: off to the provider - to sign
// in, or, signed in, to connect its account to theirs (the callback
// decides).
func (c *OAuthController) OAuthStart(w http.ResponseWriter, r *http.Request) {
	providerName := r.PathValue("provider")
	state, err := c.oauthService.NewState()
	if err != nil {
		c.LogFailure(err, "oauth start: making the state")
		c.redirectOAuthError(w, r)
		return
	}

	session, err := c.store.Get(r, entity.SessionName)
	if err != nil {
		c.LogFailure(err, "oauth start: loading the session")
		c.redirectOAuthError(w, r)
		return
	}
	session.Values[sessionKeyOAuthState] = state
	session.Values[sessionKeyOAuthDestination] = service.SafeRedirectPath(r.URL.Query().Get("destination"))
	session.Values[sessionKeyOAuthTimezone] = userTimezoneFromForm(r.URL.Query().Get("tz"), "")
	if err := session.Save(r, w); err != nil {
		c.LogFailure(err, "oauth start: saving the session")
		c.redirectOAuthError(w, r)
		return
	}

	authURL, err := c.oauthService.AuthURL(providerName, state)
	if err != nil {
		if errors.Is(err, sociallogin.ErrProviderUnknown) {
			http.NotFound(w, r)
			return
		}
		c.LogFailure(err, "oauth start: the provider's address", "provider", providerName)
		c.redirectOAuthError(w, r)
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

// OAuthCallback handles GET /auth/{provider}/callback: the provider's
// answer checked against the session's state, then the user signed in,
// signed up or their account connected (sociallogin.Service.HandleCallback);
// a refusal goes to the sign-in or profile form with its message.
func (c *OAuthController) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	providerName := r.PathValue("provider")
	ctx := r.Context()

	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		c.redirectOAuthError(w, r)
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if code == "" || state == "" {
		c.redirectOAuthError(w, r)
		return
	}

	session, err := c.store.Get(r, entity.SessionName)
	if err != nil {
		c.LogFailure(err, "oauth callback: loading the session", "provider", providerName)
		c.redirectOAuthError(w, r)
		return
	}
	sessionState, _ := session.Values[sessionKeyOAuthState].(string)
	destination, _ := session.Values[sessionKeyOAuthDestination].(string)
	timezone, _ := session.Values[sessionKeyOAuthTimezone].(string)
	delete(session.Values, sessionKeyOAuthState)
	delete(session.Values, sessionKeyOAuthDestination)
	delete(session.Values, sessionKeyOAuthTimezone)
	if err := session.Save(r, w); err != nil && c.logger != nil {
		c.logger.Warn("oauth callback: session save failed", "provider", providerName, "error", err)
	}

	result, err := c.oauthService.HandleCallback(
		ctx, w, r, providerName, code, state, sessionState, destination, httputil.ClientIP(r), timezone,
	)
	if err != nil {
		c.oauthFailure(w, r, err, providerName)
		return
	}
	// No account yet: it waits for the consents (CompleteSignup).
	if result.Signup != nil {
		if err := c.savePendingSignup(w, r, result.Signup); err != nil {
			c.LogFailure(err, "oauth callback: keeping the sign-up for the consents", "provider", providerName)
			c.redirectOAuthError(w, r)
			return
		}
		http.Redirect(w, r, CompleteSignupPath, http.StatusFound)
		return
	}
	c.renderOAuthResult(w, r, result)
}

// oauthFailure - where a refused social sign-in goes: the sign-in or the
// profile form with its message.
func (c *OAuthController) oauthFailure(w http.ResponseWriter, r *http.Request, err error, providerName string) {
	switch {
	case errors.Is(err, sociallogin.ErrRegisterDisabled):
		http.Redirect(w, r, "/login?msg=register_disabled", http.StatusFound)
	case errors.Is(err, sociallogin.ErrEmailTaken):
		http.Redirect(w, r, "/login?msg=oauth_email_taken", http.StatusFound)
	case errors.Is(err, sociallogin.ErrEmailNeeded):
		http.Redirect(w, r, "/login?msg=oauth_no_email", http.StatusFound)
	case errors.Is(err, sociallogin.ErrSignupExpired):
		http.Redirect(w, r, "/login?msg=oauth_expired", http.StatusFound)
	// Connecting from the profile: its page says why not.
	case errors.Is(err, sociallogin.ErrConnectedElsewhere):
		http.Redirect(w, r, "/me/edit?oauth=elsewhere", http.StatusFound)
	case errors.Is(err, sociallogin.ErrProviderConnected):
		http.Redirect(w, r, "/me/edit?oauth=other", http.StatusFound)
	default:
		if c.logger != nil {
			c.logger.Warn("oauth callback failed", "provider", providerName, "error", err)
		}
		c.redirectOAuthError(w, r)
	}
}

// renderOAuthResult - what follows a social sign-in done: the page saying
// to confirm the address or to wait for the approval, the profile form
// (a provider connected) or the destination.
func (c *OAuthController) renderOAuthResult(w http.ResponseWriter, r *http.Request, result *sociallogin.Result) {
	if result.ConfirmEmail {
		data := c.GetCommonData(r)
		data["email"] = result.PendingEmail
		data["pageSEO"] = PageSEOForList(i18n.T(r.Context(), "Registration"), "/user/register")
		c.setPathTrail(data, r.URL.Path, i18n.T(r.Context(), "Registration"))
		data["servicePage"] = true // the sign-in pages: a card, no sidebar
		c.RenderOrFail(w, r, "user/register_success.html", data)
		return
	}
	if result.PendingApproval {
		data := c.GetCommonData(r)
		data["email"] = result.PendingEmail
		data["pendingApproval"] = true
		data["pageSEO"] = PageSEOForList(i18n.T(r.Context(), "Registration - awaiting approval"), "/user/register")
		c.setPathTrail(data, r.URL.Path, i18n.T(r.Context(), "Registration"))
		data["servicePage"] = true // the sign-in pages: a card, no sidebar
		c.RenderOrFail(w, r, "user/register_success.html", data)
		return
	}

	if result.Connected {
		http.Redirect(w, r, "/me/edit?oauth=connected", http.StatusFound)
		return
	}
	http.Redirect(w, r, result.RedirectTo, http.StatusFound)
}

// savePendingSignup keeps p in the session for CompleteSignup. The
// session is a cookie, sent with the callback's answer next to the one
// saved before the sign-in (two Set-Cookie headers): the provider's
// picture address, which no sign-up uses and which runs to a thousand
// characters and more at Google, is left out - with it the answer's
// headers outgrew a proxy's 4 KB buffer (nginx's default
// proxy_buffer_size), and the visitor got 502 instead of the consents.
func (c *OAuthController) savePendingSignup(w http.ResponseWriter, r *http.Request, p *sociallogin.PendingSignup) error {
	kept := *p
	kept.Profile.AvatarURL = ""
	b, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("encoding the pending sign-up: %w", err)
	}
	session, err := c.store.Get(r, entity.SessionName)
	if err != nil {
		return fmt.Errorf("loading the session: %w", err)
	}
	session.Values[sessionKeyOAuthSignup] = string(b)
	return session.Save(r, w)
}

// pendingSignup - the sign-up the session keeps (nil - none).
func (c *OAuthController) pendingSignup(r *http.Request) *sociallogin.PendingSignup {
	session, err := c.store.Get(r, entity.SessionName)
	if err != nil {
		return nil
	}
	raw, _ := session.Values[sessionKeyOAuthSignup].(string)
	if raw == "" {
		return nil
	}
	var p sociallogin.PendingSignup
	if json.Unmarshal([]byte(raw), &p) != nil {
		return nil
	}
	return &p
}

// dropPendingSignup - the session keeps no sign-up any more.
func (c *OAuthController) dropPendingSignup(w http.ResponseWriter, r *http.Request) {
	session, err := c.store.Get(r, entity.SessionName)
	if err != nil {
		return
	}
	if _, ok := session.Values[sessionKeyOAuthSignup]; !ok {
		return
	}
	delete(session.Values, sessionKeyOAuthSignup)
	if err := session.Save(r, w); err != nil && c.logger != nil {
		c.logger.Warn("oauth sign-up: session save failed", "error", err)
	}
}

// CompleteSignup handles GET and POST /user/complete-signup: the consents
// a social network's sign-up waits for (sociallogin.PendingSignup in the
// session), asked and, the required ones ticked, the account made
// (sociallogin.Service.CompleteSignup); none waiting - the sign-in page.
func (c *OAuthController) CompleteSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, loggedIn := c.authService.GetUserID(r); loggedIn {
		http.Redirect(w, r, "/me", http.StatusFound)
		return
	}
	pending := c.pendingSignup(r)
	if pending == nil || time.Since(pending.Since) > sociallogin.PendingSignupTTL {
		c.dropPendingSignup(w, r)
		http.Redirect(w, r, "/login?msg=oauth_expired", http.StatusFound)
		return
	}
	errs := map[string]string{}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			c.RenderBadForm(w, r)
			return
		}
		result, err := c.oauthService.CompleteSignup(ctx, w, r, *pending, r.Form["consents"], httputil.ClientIP(r))
		switch {
		case errors.Is(err, sociallogin.ErrConsentsMissing):
			errs["consents"] = accounts.ConsentsMessage(ctx)
		case err != nil:
			c.dropPendingSignup(w, r)
			c.oauthFailure(w, r, err, pending.Provider)
			return
		default:
			c.dropPendingSignup(w, r)
			c.renderOAuthResult(w, r, result)
			return
		}
	}

	data := c.GetCommonData(r)
	data["errors"] = errs
	data["provider"] = i18n.T(ctx, OAuthProviderLabels[pending.Provider])
	if !strings.HasSuffix(pending.Email, "@oauth.local") {
		data["email"] = pending.Email
	}
	c.withConsents(r, data, c.oauthService.Consents)
	data["pageSEO"] = PageSEOForList(i18n.T(ctx, "Complete registration"), r.URL.Path)
	data["title"] = i18n.T(ctx, "Complete registration")
	c.setPathTrail(data, r.URL.Path, i18n.T(ctx, "Registration"))
	data["servicePage"] = true // the sign-in pages: a card, no sidebar
	c.RenderOrFail(w, r, "user/complete_signup.html", data)
}

// CompleteProfile handles GET and POST /user/complete-profile: the
// required profile fields a social sign-up left empty, asked for and
// saved; a user with none to fill goes on to the destination.
func (c *OAuthController) CompleteProfile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, loggedIn := c.authService.GetUserID(r)
	if !loggedIn {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	user, err := c.userService.ByID(ctx, userID)
	if err != nil || user == nil {
		c.LogFailure(err, "loading the user", "userID", userID)
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	if !c.oauthService.NeedsCompleteProfile(ctx, user) {
		dest := service.SafeRedirectPath(r.URL.Query().Get("destination"))
		if dest == "" {
			dest = "/me"
		}
		http.Redirect(w, r, dest, http.StatusFound)
		return
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			c.RenderBadForm(w, r)
			return
		}
		fields := c.oauthService.UserFields()
		values, fieldError, err := ReadRequiredFields(ctx, fields, r.FormValue)
		if err != nil {
			c.LogFailure(err, "error reading user fields")
			httputil.InternalServerError(w)
			return
		}
		if fieldError != "" {
			data := c.GetCommonData(r)
			data["errors"] = map[string]string{"user_fields": fieldError}
			data["signupFields"] = RequiredFieldInputs(r, fields)
			data["destination"] = r.FormValue("destination")
			data["pageSEO"] = PageSEOForList(i18n.T(r.Context(), "Complete registration"), r.URL.Path)
			data["title"] = i18n.T(r.Context(), "Complete registration")
			c.setPathTrail(data, r.URL.Path, i18n.T(r.Context(), "Complete registration"))
			c.RenderOrFail(w, r, "user/complete_profile.html", data)
			return
		}
		if err := fields.SaveValues(ctx, user.ID, values); err != nil {
			c.LogFailure(err, "error saving the user's profile fields", "user_id", user.ID)
			httputil.InternalServerError(w)
			return
		}
		dest := service.SafeRedirectPath(r.FormValue("destination"))
		if dest == "" {
			dest = "/me"
		}
		http.Redirect(w, r, dest, http.StatusFound)
		return
	}

	data := c.GetCommonData(r)
	data["destination"] = r.URL.Query().Get("destination")
	data["errors"] = map[string]string{}
	data["signupFields"] = RequiredFieldInputs(r, c.oauthService.UserFields())
	data["pageSEO"] = PageSEOForList(i18n.T(r.Context(), "Complete registration"), r.URL.Path)
	data["title"] = i18n.T(r.Context(), "Complete registration")
	c.setPathTrail(data, r.URL.Path, i18n.T(r.Context(), "Complete registration"))
	c.RenderOrFail(w, r, "user/complete_profile.html", data)
}

// Disconnect handles POST /auth/{provider}/disconnect: the provider's
// account no longer signs in to the user's (not when the account has no
// address a password reset could reach). Back to the profile form.
func (c *OAuthController) Disconnect(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, err := c.GetCurrentUser(r)
	if err != nil || user == nil {
		c.RenderForbidden(w, r)
		return
	}
	switch err := c.oauthService.Disconnect(ctx, user, r.PathValue("provider")); {
	case errors.Is(err, sociallogin.ErrLastSignIn):
		http.Redirect(w, r, "/me/edit?oauth=last", http.StatusSeeOther)
	case err != nil:
		c.LogFailure(err, "disconnecting a social network", "user_id", user.ID)
		http.Redirect(w, r, "/me/edit?oauth=error", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/me/edit?oauth=disconnected", http.StatusSeeOther)
	}
}

func (c *OAuthController) redirectOAuthError(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login?msg=oauth_error", http.StatusFound)
}
