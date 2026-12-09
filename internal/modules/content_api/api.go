package contentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/ratelimit"
)

// The API at /api/v1/ (manifest.APIPath): read-only JSON of the site's
// content (modulekit.ContentRepresenter). A request reads as the account
// of its token (Authorization: Bearer) or, the settings allowing, as a
// guest; the session's cookie is never looked at, so a page of another
// site can't read through a signed-in browser. Every answer: CORS open to
// any origin (no credentials), {"data": …} or {"error": {"code",
// "message"}}.

// The error codes of the API's answers.
const (
	codeUnauthorized = "unauthorized"
	codeInvalidToken = "invalid_token"
	codeNotFound     = "not_found"
	codeBadRequest   = "bad_request"
	codeRateLimited  = "rate_limited"
	codeMaintenance  = "maintenance"
	codeInternal     = "internal"
)

// API - the API's handlers.
type API struct {
	service *Service
	content modulekit.ContentRepresenter
	types   modulekit.ContentTypeService
	auth    modulekit.AuthService
	limits  *limiters
	logger  *slog.Logger
}

// NewAPI creates the API's handlers.
func NewAPI(service *Service, content modulekit.ContentRepresenter, types modulekit.ContentTypeService, auth modulekit.AuthService, logger *slog.Logger) *API {
	return &API{service: service, content: content, types: types, auth: auth, limits: &limiters{}, logger: logger}
}

// reader - whom a request reads as: a token's account, or a guest (nil
// User) - and the settings it is read under.
type reader struct {
	Token    *Token
	User     *modulekit.User
	Settings Settings
}

// options - the content represented for rd at the request's site: its
// unpublished content too for a token that reads it.
func (rd reader) options(r *http.Request) modulekit.RepresentOptions {
	return modulekit.RepresentOptions{BaseURL: modulekit.PublicBaseURL(r), User: rd.User, Unpublished: rd.unpublished(), Exclude: rd.Settings.Exclude}
}

// unpublished - whether rd reads its account's unpublished content too
// (its token's Unpublished).
func (rd reader) unpublished() bool { return rd.Token != nil && rd.Token.Unpublished }

// limiters - the rate limiters, one a rate (requests a minute), made as
// a rate is first asked for: a token and a guest's address of the same
// rate share one, each its own bucket in it; a changed rate starts a new
// one, the others keep counting.
type limiters struct {
	mu     sync.Mutex
	byRate map[int]*ratelimit.RateLimiter
}

func (l *limiters) of(rate int) *ratelimit.RateLimiter {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byRate == nil {
		l.byRate = map[int]*ratelimit.RateLimiter{}
	}
	rl, ok := l.byRate[rate]
	if !ok {
		rl = ratelimit.NewRateLimiter(rate, burst(rate))
		l.byRate[rate] = rl
	}
	return rl
}

// cors - the headers every answer has: any origin may read it (it never
// takes cookies), the clients' scripts see the rate's headers.
func cors(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", "X-RateLimit-Limit, X-RateLimit-Remaining, Retry-After")
	h.Add("Vary", "Authorization")
}

// writeError answers with the error code and its message.
func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// writeData answers 200 with data.
func writeData(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

// writeJSON answers status with v as JSON: its HTML as it is (texts are
// HTML), not escaped.
func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"The answer could not be encoded."}}` + "\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// Preflight answers a browser's CORS preflight of any address of the API.
func (a *API) Preflight(w http.ResponseWriter, _ *http.Request) {
	cors(w)
	h := w.Header()
	h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Authorization")
	h.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

// NotFound answers an address of the API that isn't one.
func (a *API) NotFound(w http.ResponseWriter, _ *http.Request) {
	cors(w)
	writeError(w, http.StatusNotFound, codeNotFound, "No such address in the API.")
}

// endpoint - h behind what every endpoint does first: CORS, whom the
// request reads as, maintenance mode, the rate, the answer's caching.
func (a *API) endpoint(h func(w http.ResponseWriter, r *http.Request, rd reader)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		ctx := r.Context()
		settings, err := a.service.Settings(ctx)
		if err != nil {
			a.failed(w, err, "loading the content API settings")
			return
		}
		rd, ok := a.reader(w, r, settings)
		if !ok {
			return
		}
		if modulekit.MaintenanceOn(r) && (rd.User == nil || !a.auth.CanUseSiteInMaintenanceMode(ctx, rd.User)) {
			w.Header().Set("Retry-After", "300")
			writeError(w, http.StatusServiceUnavailable, codeMaintenance, "The site is under maintenance.")
			return
		}
		if !a.allow(w, r, rd) {
			return
		}
		if rd.Token != nil {
			w.Header().Set("Cache-Control", "private, no-store")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=60")
		}
		h(w, r, rd)
	})
}

// reader - whom r reads as: its token's account, or a guest when it has
// no token and the settings allow; ok=false - answered 401.
func (a *API) reader(w http.ResponseWriter, r *http.Request, settings Settings) (reader, bool) {
	header := r.Header.Get("Authorization")
	if header == "" {
		if !settings.GuestRead {
			w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
			writeError(w, http.StatusUnauthorized, codeUnauthorized, "A token is required: Authorization: Bearer <token>.")
			return reader{}, false
		}
		return reader{Settings: settings}, true
	}
	invalid := func() (reader, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="api", error="invalid_token"`)
		writeError(w, http.StatusUnauthorized, codeInvalidToken, "The token is invalid or expired.")
		return reader{}, false
	}
	raw, ok := bearerToken(header)
	if !ok {
		return invalid()
	}
	token, user, err := a.service.Authenticate(r.Context(), raw)
	if errors.Is(err, ErrInvalidToken) {
		return invalid()
	}
	if err != nil {
		a.failed(w, err, "checking a content API token")
		return reader{}, false
	}
	return reader{Token: &token, User: user, Settings: settings}, true
}

// allow takes the request from its rate - its token's (its own, else
// the settings'), a guest's address's - and tells the client what is
// left; false - over it, answered 429.
func (a *API) allow(w http.ResponseWriter, r *http.Request, rd reader) bool {
	rate, key := rd.Settings.GuestRate, "ip:"+httputil.ClientIP(r)
	if rd.Token != nil {
		rate, key = rd.Settings.TokenRate, "token:"+strconv.Itoa(rd.Token.ID)
		if rd.Token.RateLimit > 0 {
			rate = rd.Token.RateLimit
		}
	}
	rl := a.limits.of(rate)
	ok, left := rl.Take(key)
	h := w.Header()
	h.Set("X-RateLimit-Limit", strconv.Itoa(rate))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(left))
	if !ok {
		h.Set("Retry-After", strconv.Itoa(rl.RetryAfter()))
		writeError(w, http.StatusTooManyRequests, codeRateLimited, "Too many requests: "+strconv.Itoa(rate)+" a minute. Wait and try again.")
		return false
	}
	return true
}

// failed logs err and answers 500.
func (a *API) failed(w http.ResponseWriter, err error, msg string, args ...any) {
	a.logger.Error(msg, append([]any{"error", err}, args...)...)
	writeError(w, http.StatusInternalServerError, codeInternal, "Something went wrong on the site.")
}

// Content answers GET /api/v1/content/{id}: the content item.
func (a *API) Content(w http.ResponseWriter, r *http.Request, rd reader) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, codeNotFound, "No such content.")
		return
	}
	a.item(w, func(ctx context.Context) (modulekit.ContentItem, error) {
		return a.content.Node(ctx, id, rd.options(r))
	}, r, "id", id)
}

// ContentByPath answers GET /api/v1/content/by-path?path=…: the content
// item at its page's address.
func (a *API) ContentByPath(w http.ResponseWriter, r *http.Request, rd reader) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "The path parameter is required: ?path=/news/an-article.")
		return
	}
	a.item(w, func(ctx context.Context) (modulekit.ContentItem, error) {
		return a.content.ByPath(ctx, path, rd.options(r))
	}, r, "path", path)
}

// item answers with the content item load gives: 404 - none the reader
// may view.
func (a *API) item(w http.ResponseWriter, load func(context.Context) (modulekit.ContentItem, error), r *http.Request, logArgs ...any) {
	item, err := load(r.Context())
	if modulekit.IsNotFound(err) {
		writeError(w, http.StatusNotFound, codeNotFound, "No such content.")
		return
	}
	if err != nil {
		a.failed(w, err, "representing content for the content API", logArgs...)
		return
	}
	writeData(w, item)
}
