package contentapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The module's page (manifest.AdminPath): its tokens - made (the token
// shown once, on the page the form answers with), listed, revoked - and
// its settings: reading without a token, the rates, the fields not given.

// Controller - the module's page.
type Controller struct {
	*modulekit.BaseController
	service *Service
	api     *API
	types   modulekit.ContentTypeService
	users   modulekit.UserRepository
}

// NewController creates the module's page on base.
func NewController(base *modulekit.BaseController, service *Service, api *API, types modulekit.ContentTypeService, users modulekit.UserRepository) *Controller {
	base.SetLogger(base.Logger().With("component", "content_api.handler"))
	return &Controller{BaseController: base, service: service, api: api, types: types, users: users}
}

// allowed - whether the request's user may administer the API; answers
// 403 when not.
func (c *Controller) allowed(w http.ResponseWriter, r *http.Request) (*modulekit.User, bool) {
	user, err := c.GetCurrentUser(r)
	if err != nil || user == nil || !c.AuthService().HasPermission(r.Context(), user, manifest.PermAdminister) {
		c.RenderForbidden(w, r)
		return nil, false
	}
	return user, true
}

// excludeType - a type on the settings' list of fields not given: a
// content type or a field set, its fields that hold values.
type excludeType struct {
	Def      modulekit.ContentTypeDef
	FieldSet bool
	Fields   []excludeField
}

// excludeField - a field of the list: Excluded - not given.
type excludeField struct {
	modulekit.FieldInstanceDef
	Excluded bool
}

// excludeTypes - the content types and the field sets with their fields
// that hold values, marked as settings leave them out.
func (c *Controller) excludeTypes(ctx context.Context, settings Settings) ([]excludeType, error) {
	types, err := c.types.ContentTypes(ctx)
	if err != nil {
		return nil, err
	}
	sets, err := c.types.FieldSets(ctx)
	if err != nil {
		return nil, err
	}
	var out []excludeType
	for i, def := range slices.Concat(types, sets) {
		fields, err := c.types.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			return nil, err
		}
		t := excludeType{Def: def, FieldSet: i >= len(types)}
		for _, f := range fields.SortBySortOrder() {
			if f.FieldType != modulekit.FieldTypeGroup {
				t.Fields = append(t.Fields, excludeField{FieldInstanceDef: f, Excluded: settings.Excluded(def.MachineName, f.MachineName)})
			}
		}
		if len(t.Fields) > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

// tokenRow - a token on the list: the account it reads as and who made
// it (nil - deleted since).
type tokenRow struct {
	Token
	Account *modulekit.User
	Creator *modulekit.User
	// Active - its account is active: the token reads.
	Active bool
}

// tokenRows - tokens with their accounts.
func (c *Controller) tokenRows(ctx context.Context, tokens []Token) ([]tokenRow, error) {
	var ids []int
	for _, t := range tokens {
		ids = append(ids, t.UserID)
		if t.CreatedBy > 0 {
			ids = append(ids, t.CreatedBy)
		}
	}
	users := map[int]modulekit.User{}
	if len(ids) > 0 {
		var err error
		if users, err = c.users.ByIDs(ctx, ids); err != nil {
			return nil, err
		}
	}
	rows := make([]tokenRow, 0, len(tokens))
	for _, t := range tokens {
		row := tokenRow{Token: t}
		if u, ok := users[t.UserID]; ok {
			row.Account, row.Active = &u, u.Status == modulekit.UserStatusActive
		}
		if u, ok := users[t.CreatedBy]; ok {
			row.Creator = &u
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// pageState - what the page shows besides the saved: the token just
// made (shown once), the forms as typed when they weren't saved and why
// (error - the code of admin_alerts).
type pageState struct {
	NewToken string
	Error    string
	Form     *tokenForm
	Settings *Settings
}

// tokenForm - the new token's form as typed.
type tokenForm struct {
	NewToken
	UserName string
	// DaysInput - the days as typed.
	DaysInput string
}

// Page renders GET /admin/config/content-api.
func (c *Controller) Page(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	c.render(w, r, pageState{Error: r.URL.Query().Get("error")})
}

// Reference renders GET /admin/config/content-api/reference: the API's
// reference - its OpenAPI document in Swagger UI, which sends requests
// with a token typed into its Authorize.
func (c *Controller) Reference(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	ctx := r.Context()
	data := c.AdminPageData(r)
	data["title"] = i18n.T(ctx, "API reference")
	data["pageSEO"] = modulekit.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", data["title"])}
	data["openapiURL"] = manifest.AdminPath + "/openapi.json"
	data["apiURL"] = strings.TrimSuffix(modulekit.PublicBaseURL(r), "/") + manifest.APIPath + "openapi.json"
	c.RenderOrFail(w, r, "admin/content_api_reference.html", data)
}

// OpenAPI answers GET /admin/config/content-api/openapi.json: the API's
// OpenAPI document as the administrator reads the site (every type they
// may view), for the reference page.
func (c *Controller) OpenAPI(w http.ResponseWriter, r *http.Request) {
	user, ok := c.allowed(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	settings, err := c.service.Settings(ctx)
	if err != nil {
		c.LogFailure(err, "loading the content API settings")
		httputil.InternalServerError(w)
		return
	}
	doc, err := c.api.document(ctx, modulekit.PublicBaseURL(r), reader{User: user, Settings: settings})
	if err != nil {
		c.LogFailure(err, "building the content API's OpenAPI document")
		httputil.InternalServerError(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, doc)
}

// render renders the page in state st.
func (c *Controller) render(w http.ResponseWriter, r *http.Request, st pageState) {
	ctx := r.Context()
	settings, err := c.service.Settings(ctx)
	if err != nil {
		c.LogFailure(err, "loading the content API settings")
		httputil.InternalServerError(w)
		return
	}
	if st.Settings != nil {
		settings = *st.Settings
	}
	types, err := c.excludeTypes(ctx, settings)
	if err != nil {
		c.LogFailure(err, "loading the content types for the content API settings")
		httputil.InternalServerError(w)
		return
	}
	tokens, err := c.service.Tokens(ctx)
	if err != nil {
		c.LogFailure(err, "loading the content API tokens")
		httputil.InternalServerError(w)
		return
	}
	rows, err := c.tokenRows(ctx, tokens)
	if err != nil {
		c.LogFailure(err, "loading the content API tokens' accounts")
		httputil.InternalServerError(w)
		return
	}
	form := st.Form
	if form == nil {
		form = &tokenForm{}
	}
	data := c.AdminPageData(r)
	data["title"] = i18n.T(ctx, "Content API")
	data["pageSEO"] = modulekit.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", data["title"])}
	data["settings"] = settings
	data["types"] = types
	data["tokens"] = rows
	data["maxDays"] = MaxTokenDays
	data["form"] = form
	data["newToken"] = st.NewToken
	data["apiURL"] = strings.TrimSuffix(modulekit.PublicBaseURL(r), "/") + manifest.APIPath
	data["minRate"], data["maxRate"] = MinRate, MaxRate
	data["saved"] = r.URL.Query().Get("success") == "saved"
	data["revoked"] = r.URL.Query().Get("success") == "revoked"
	data["error"] = st.Error
	c.RenderOrFail(w, r, "admin/content_api.html", data)
}

// SaveSettings handles POST /admin/config/content-api: the settings
// form. A rate out of range - the page again, as typed.
func (c *Controller) SaveSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		c.RenderBadForm(w, r)
		return
	}
	ctx := r.Context()
	settings := Settings{GuestRead: r.FormValue("guest_read") == "1", TokenRate: formInt(r, "token_rate"), GuestRate: formInt(r, "guest_rate")}
	// The fields ticked, of the types there are.
	types, err := c.excludeTypes(ctx, Settings{})
	if err != nil {
		c.LogFailure(err, "loading the content types for the content API settings")
		httputil.InternalServerError(w)
		return
	}
	ticked := map[string]bool{}
	for _, v := range r.Form["exclude"] {
		ticked[v] = true
	}
	for _, t := range types {
		for _, f := range t.Fields {
			if ticked[t.Def.MachineName+"/"+f.MachineName] {
				if settings.Exclude == nil {
					settings.Exclude = map[string][]string{}
				}
				settings.Exclude[t.Def.MachineName] = append(settings.Exclude[t.Def.MachineName], f.MachineName)
			}
		}
	}
	if err := c.service.SaveSettings(ctx, settings); err != nil {
		if errors.Is(err, ErrSettingsRate) {
			c.render(w, r, pageState{Error: "rate", Settings: &settings})
			return
		}
		c.LogFailure(err, "saving the content API settings")
		http.Redirect(w, r, manifest.AdminPath+"?error=save", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, manifest.AdminPath+"?success=saved", http.StatusSeeOther)
}

// tokenErrorCodes - the page's error code of each reason a token isn't
// made.
var tokenErrorCodes = map[error]string{
	ErrTokenLabel:   "token-label",
	ErrTokenUser:    "token-user",
	ErrTokenAccount: "token-account",
	ErrTokenExpiry:  "token-expiry",
	ErrTokenRate:    "token-rate",
}

// CreateToken handles POST /admin/config/content-api/tokens: makes the
// token and answers with the page showing it, once (it isn't kept); not
// made - the page with the form as typed and why.
func (c *Controller) CreateToken(w http.ResponseWriter, r *http.Request) {
	user, ok := c.allowed(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		c.RenderBadForm(w, r)
		return
	}
	ctx := r.Context()
	days := strings.TrimSpace(r.FormValue("days"))
	form := tokenForm{NewToken: NewToken{Label: r.FormValue("label"), UserID: formInt(r, "user_id"), Days: tokenDays(days), RateLimit: formInt(r, "rate_limit"),
		Unpublished: r.FormValue("unpublished") == "1"}, UserName: r.FormValue("user_name"), DaysInput: days}
	raw, token, err := c.service.CreateToken(ctx, form.NewToken, user)
	if err != nil {
		for e, code := range tokenErrorCodes {
			if errors.Is(err, e) {
				c.render(w, r, pageState{Error: code, Form: &form})
				return
			}
		}
		c.LogFailure(err, "making a content API token")
		c.render(w, r, pageState{Error: "token", Form: &form})
		return
	}
	recordToken(ctx, ActionTokenCreate, token, c.accountName(ctx, token.UserID))
	// The token is on this page only: never cached, never kept.
	w.Header().Set("Cache-Control", "no-store")
	c.render(w, r, pageState{NewToken: raw})
}

// RevokeToken handles POST /admin/config/content-api/tokens/{id}/revoke.
func (c *Controller) RevokeToken(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	id, ok := c.PathID(r)
	if !ok {
		http.Redirect(w, r, manifest.AdminPath, http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	token, err := c.service.RevokeToken(ctx, id)
	if modulekit.IsNotFound(err) {
		http.Redirect(w, r, manifest.AdminPath, http.StatusSeeOther)
		return
	}
	if err != nil {
		c.LogFailure(err, "revoking a content API token", "token_id", id)
		http.Redirect(w, r, manifest.AdminPath+"?error=revoke", http.StatusSeeOther)
		return
	}
	recordToken(ctx, ActionTokenRevoke, token, c.accountName(ctx, token.UserID))
	http.Redirect(w, r, manifest.AdminPath+"?success=revoked", http.StatusSeeOther)
}

// accountName - the name of account id ("#id" - gone).
func (c *Controller) accountName(ctx context.Context, id int) string {
	if u, err := c.users.ByID(ctx, id); err == nil && u != nil {
		return u.Username
	}
	return "#" + strconv.Itoa(id)
}

// formInt - the form's whole number name (0 - none, or not a number).
// tokenDays - the days a token works, as typed: empty - 0 (until
// revoked); not a number of days - -1 (ErrTokenExpiry).
func tokenDays(typed string) int {
	if typed == "" {
		return 0
	}
	n, err := strconv.Atoi(typed)
	if err != nil || n < 1 {
		return -1
	}
	return n
}

func formInt(r *http.Request, name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(r.FormValue(name)))
	return n
}
