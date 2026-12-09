package contentapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// apiMux - the module's routes on a mux with the site's catch-all
// (GET /): registering them doesn't conflict with it.
func apiMux(t *testing.T, api *API) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "the site's page", http.StatusNotFound) })
	pass := func(h http.Handler) http.Handler { return h }
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("the routes conflict: %v", r)
		}
	}()
	RegisterRoutes(mux, api, &Controller{}, pass)
	return mux
}

// apiAnswer - an answer of the API: its status, headers and JSON.
type apiAnswer struct {
	status int
	header http.Header
	body   string
	json   map[string]any
}

// get asks mux for path with the Authorization header (none - "").
func get(t *testing.T, mux http.Handler, path, authorization string, opts ...func(*http.Request) *http.Request) apiAnswer {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	for _, o := range opts {
		r = o(r)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	a := apiAnswer{status: w.Code, header: w.Header(), body: w.Body.String()}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("%s: Content-Type %q", path, ct)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &a.json); err != nil {
		t.Fatalf("%s: not JSON: %v\n%s", path, err, a.body)
	}
	return a
}

// errorCode - the answer's error code ("" - none).
func (a apiAnswer) errorCode() string {
	e, _ := a.json["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

// makeToken - a token made for account userID with rate (0 - the
// settings').
func makeToken(t *testing.T, svc *Service, userID, rate int) string {
	t.Helper()
	raw, _, err := svc.CreateToken(context.Background(), NewToken{Label: "Test", UserID: userID, RateLimit: rate}, testUser(4))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Without a token, the settings not allowing it: 401 with the scheme to
// use; every answer open to any origin, never cached when an error.
func TestAPINeedsToken(t *testing.T) {
	api, _, _ := testAPI(newMemStore())
	a := get(t, apiMux(t, api), "/api/v1/content/7", "")
	if a.status != http.StatusUnauthorized || a.errorCode() != codeUnauthorized {
		t.Fatalf("%d %s", a.status, a.body)
	}
	for name, want := range map[string]string{
		"WWW-Authenticate": `Bearer realm="api"`, "Access-Control-Allow-Origin": "*", "Cache-Control": "no-store", "Vary": "Authorization",
	} {
		if got := a.header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if msg, _ := a.json["error"].(map[string]any)["message"].(string); msg == "" {
		t.Error("no message")
	}
}

// Reading without a token, allowed: a guest's view (no account), cached
// publicly a minute; the HTML of texts as it is.
func TestAPIGuest(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60, Exclude: map[string][]string{"film": {"subtitle"}}}
	api, _, content := testAPI(st)
	a := get(t, apiMux(t, api), "/api/v1/content/7", "")
	if a.status != http.StatusOK {
		t.Fatalf("%d %s", a.status, a.body)
	}
	if content.last.User != nil {
		t.Errorf("read as %+v, want a guest", content.last.User)
	}
	if len(content.last.Exclude["film"]) != 1 {
		t.Errorf("exclude: %v", content.last.Exclude)
	}
	if got := a.header.Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("Cache-Control %q", got)
	}
	if !strings.Contains(a.body, `"title":"Whale <3"`) || !strings.Contains(a.body, `"html":"<p>Deep</p>"`) {
		t.Errorf("HTML escaped, or no data: %s", a.body)
	}
	if data, _ := a.json["data"].(map[string]any); data["id"] != float64(7) {
		t.Errorf("data: %v", a.json)
	}
}

// A token reads as its account, its answers never cached; a token that
// isn't one - 401 invalid_token.
func TestAPIToken(t *testing.T) {
	api, svc, content := testAPI(newMemStore())
	mux := apiMux(t, api)
	raw := makeToken(t, svc, 3, 0)
	a := get(t, mux, "/api/v1/content/7", "Bearer "+raw)
	if a.status != http.StatusOK {
		t.Fatalf("%d %s", a.status, a.body)
	}
	if content.last.User == nil || content.last.User.ID != 3 {
		t.Errorf("read as %+v, want the token's account", content.last.User)
	}
	if content.last.BaseURL != "http://example.com" {
		t.Errorf("base URL %q", content.last.BaseURL)
	}
	if got := a.header.Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	blocked := makeToken(t, svc, 4, 0)
	svc.users = fakeUsers{3: testUsers[3], 4: testUsers[5]}
	for what, header := range map[string]string{
		"another scheme":      "Basic " + raw,
		"not ours":            "Bearer ghp_abc",
		"unknown":             "Bearer kapi_" + strings.Repeat("0", 48),
		"its account blocked": "Bearer " + blocked,
	} {
		a := get(t, mux, "/api/v1/types", header)
		if a.status != http.StatusUnauthorized || a.errorCode() != codeInvalidToken || !strings.Contains(a.header.Get("WWW-Authenticate"), `error="invalid_token"`) {
			t.Errorf("%s: %d %s %v", what, a.status, a.body, a.header)
		}
	}
}

// The content by ID and by address: missing or not an ID - 404, no
// address - 400; an address the API hasn't - its 404, not the site's page.
func TestAPIContent(t *testing.T) {
	api, svc, _ := testAPI(newMemStore())
	mux := apiMux(t, api)
	auth := "Bearer " + makeToken(t, svc, 3, 0)
	for path, want := range map[string]struct {
		status int
		code   string
	}{
		"/api/v1/content/7":                         {http.StatusOK, ""},
		"/api/v1/content/8":                         {http.StatusNotFound, codeNotFound},
		"/api/v1/content/x":                         {http.StatusNotFound, codeNotFound},
		"/api/v1/content/-7":                        {http.StatusNotFound, codeNotFound},
		"/api/v1/content/by-path?path=/films/whale": {http.StatusOK, ""},
		"/api/v1/content/by-path?path=/films/sea":   {http.StatusNotFound, codeNotFound},
		"/api/v1/content/by-path":                   {http.StatusBadRequest, codeBadRequest},
		"/api/v1/":                                  {http.StatusNotFound, codeNotFound},
		"/api/v1/nodes/7":                           {http.StatusNotFound, codeNotFound},
	} {
		if a := get(t, mux, path, auth); a.status != want.status || a.errorCode() != want.code {
			t.Errorf("%s: %d %s, want %d %s", path, a.status, a.body, want.status, want.code)
		}
	}
}

// The types a reader may view with the fields given, in order: no group,
// none excluded; a text's HTML told.
func TestAPITypes(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60, Exclude: map[string][]string{"film": {"subtitle"}}}
	api, svc, _ := testAPI(st)
	mux := apiMux(t, api)
	guest := get(t, mux, "/api/v1/types", "")
	want := `{"data":[{"type":"film","label":"Film","description":"Films.","fields":[{"name":"body","label":"Body","type":"text","multiple":false,"html":true},{"name":"cast","label":"Cast","type":"user","multiple":true}]}]}`
	if strings.TrimSpace(guest.body) != want {
		t.Errorf("a guest's types:\n%s\nwant\n%s", guest.body, want)
	}
	reader := get(t, mux, "/api/v1/types", "Bearer "+makeToken(t, svc, 3, 0))
	if !strings.Contains(reader.body, `"type":"memo"`) {
		t.Errorf("a reader's types: no memo they may view: %s", reader.body)
	}
}

// The rate: the settings' of a token, its own, a guest address's - each
// its own bucket; the client told what is left, and over it when to try
// again.
func TestAPIRate(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 2, GuestRate: 2}
	api, svc, _ := testAPI(st)
	mux := apiMux(t, api)
	ask := func(auth string, opts ...func(*http.Request) *http.Request) apiAnswer {
		return get(t, mux, "/api/v1/content/7", auth, opts...)
	}
	// The settings' 2 a minute: 1 at once.
	tok := "Bearer " + makeToken(t, svc, 3, 0)
	if a := ask(tok); a.status != http.StatusOK || a.header.Get("X-RateLimit-Limit") != "2" || a.header.Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("first: %d %v", a.status, a.header)
	}
	a := ask(tok)
	if a.status != http.StatusTooManyRequests || a.errorCode() != codeRateLimited || a.header.Get("Retry-After") != "30" {
		t.Errorf("over the rate: %d %s %v", a.status, a.body, a.header)
	}
	// Its own 6 a minute: 3 at once.
	own := "Bearer " + makeToken(t, svc, 3, 6)
	for i := range 3 {
		if a := ask(own); a.status != http.StatusOK || a.header.Get("X-RateLimit-Limit") != "6" {
			t.Fatalf("own rate, request %d: %d %v", i+1, a.status, a.header)
		}
	}
	if a := ask(own); a.status != http.StatusTooManyRequests {
		t.Errorf("over its own rate: %d", a.status)
	}
	// A guest by address: another's bucket isn't theirs.
	from := func(ip string) func(*http.Request) *http.Request {
		return func(r *http.Request) *http.Request { r.RemoteAddr = ip + ":1234"; return r }
	}
	if a := ask("", from("192.0.2.1")); a.status != http.StatusOK {
		t.Fatalf("guest: %d", a.status)
	}
	if a := ask("", from("192.0.2.1")); a.status != http.StatusTooManyRequests {
		t.Errorf("guest over the rate: %d", a.status)
	}
	if a := ask("", from("192.0.2.2")); a.status != http.StatusOK {
		t.Errorf("another guest: %d", a.status)
	}
}

// Maintenance mode: 503 to all but an account that may use the site then.
func TestAPIMaintenance(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, svc, _ := testAPI(st)
	mux := apiMux(t, api)
	for who, want := range map[string]int{
		"":                                  http.StatusServiceUnavailable,
		"Bearer " + makeToken(t, svc, 3, 0): http.StatusServiceUnavailable,
		"Bearer " + makeToken(t, svc, 4, 0): http.StatusOK,
	} {
		a := get(t, mux, "/api/v1/content/7", who, testkit.InMaintenance)
		if a.status != want || (want != http.StatusOK && a.errorCode() != codeMaintenance) {
			t.Errorf("%q: %d %s, want %d", who, a.status, a.body, want)
		}
	}
}

// A browser's preflight: any address, any origin, the Authorization
// header allowed.
func TestAPIPreflight(t *testing.T) {
	api, _, _ := testAPI(newMemStore())
	r := httptest.NewRequest(http.MethodOptions, "/api/v1/content/7", nil)
	r.Header.Set("Origin", "https://app.example.org")
	r.Header.Set("Access-Control-Request-Headers", "authorization")
	w := httptest.NewRecorder()
	apiMux(t, api).ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("%d", w.Code)
	}
	for name, want := range map[string]string{
		"Access-Control-Allow-Origin": "*", "Access-Control-Allow-Headers": "Authorization", "Access-Control-Allow-Methods": "GET, HEAD, OPTIONS",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Error("credentials allowed")
	}
}
