package contentapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
)

// routes - a Mux recording the patterns registered.
type routes []string

func (r *routes) Handle(pattern string, _ http.Handler) { *r = append(*r, pattern) }
func (r *routes) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	*r = append(*r, pattern)
}

// Every GET address of the API is in its document, and the document has
// no address the API hasn't (the catch-all answering not_found isn't
// one); each is in one of the document's sections.
func TestOpenAPIPaths(t *testing.T) {
	var registered routes
	RegisterRoutes(&registered, &API{}, &Controller{}, func(h http.Handler) http.Handler { return h })
	var api []string
	for _, p := range registered {
		if path, ok := strings.CutPrefix(p, "GET "+manifest.APIPath); ok && path != "" {
			api = append(api, "/"+path)
		}
	}
	var documented []string
	for path := range paths(nil) {
		documented = append(documented, path)
	}
	slices.Sort(api)
	slices.Sort(documented)
	if !slices.Equal(api, documented) {
		t.Errorf("the API's addresses %v, the document's %v", api, documented)
	}
	var sections []any
	for _, tag := range docTags {
		sections = append(sections, tag.(map[string]any)["name"])
	}
	for path, item := range paths(nil) {
		tags, _ := item.(map[string]any)["get"].(map[string]any)["tags"].([]any)
		if len(tags) != 1 || !slices.Contains(sections, tags[0]) {
			t.Errorf("%s: in sections %v, want one of %v", path, tags, sections)
		}
	}
}

// The document: a reader's types (a guest doesn't view memo), the fields
// given typed (excluded, group - not there), the field sets; not in
// {"data"}; every $ref names something in it; the guest's way in listed
// only when the settings allow it.
func TestOpenAPIDocument(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60, Exclude: map[string][]string{"film": {"subtitle"}}}
	api, svc, _ := testAPI(st)
	mux := apiMux(t, api)

	guest := get(t, mux, "/api/v1/openapi.json", "")
	if guest.status != http.StatusOK || guest.json["openapi"] != "3.1.0" {
		t.Fatalf("%d %.300s", guest.status, guest.body)
	}
	if guest.header.Get("X-RateLimit-Limit") == "" {
		t.Error("not through the API's rate")
	}
	schemas := guest.json["components"].(map[string]any)["schemas"].(map[string]any)
	if schemas["Content.memo"] != nil || schemas["Content.film"] == nil || schemas["Component.quote"] == nil {
		t.Errorf("a guest's schemas: %v", keys(schemas))
	}
	fields := schemas["Content.film"].(map[string]any)["properties"].(map[string]any)["fields"].(map[string]any)["properties"].(map[string]any)
	if got := keys(fields); !slices.Equal(got, []string{"body", "cast"}) {
		t.Errorf("film's fields %v, want body and cast (subtitle excluded, facts a group)", got)
	}
	if raw, _ := json.Marshal(fields["body"]); !strings.Contains(string(raw), `"#/components/schemas/Text"`) {
		t.Errorf("body, a text with HTML: %s", raw)
	}
	if raw, _ := json.Marshal(fields["cast"]); !strings.Contains(string(raw), `"type":"array"`) || !strings.Contains(string(raw), `"#/components/schemas/User"`) {
		t.Errorf("cast, users: %s", raw)
	}
	if servers := guest.json["servers"].([]any); servers[0].(map[string]any)["url"] != "http://example.com/api/v1" {
		t.Errorf("servers: %v", servers)
	}
	if security := guest.json["security"].([]any); len(security) != 2 {
		t.Errorf("security with guest reading: %v", security)
	}
	checkRefs(t, guest.json)
	list := guest.json["paths"].(map[string]any)["/content"].(map[string]any)["get"].(map[string]any)
	var params []string
	for _, p := range list["parameters"].([]any) {
		p := p.(map[string]any)
		params = append(params, p["name"].(string))
		if p["name"] == "type" {
			if enum := p["schema"].(map[string]any)["items"].(map[string]any)["enum"]; len(enum.([]any)) != 1 || enum.([]any)[0] != "film" {
				t.Errorf("the list's types for a guest: %v", enum)
			}
		}
	}
	if !slices.Equal(params, listParams) {
		t.Errorf("the list's parameters documented %v, taken %v", params, listParams)
	}

	reader := get(t, mux, "/api/v1/openapi.json", "Bearer "+makeToken(t, svc, 3, 0))
	if reader.json["components"].(map[string]any)["schemas"].(map[string]any)["Content.memo"] == nil {
		t.Error("a reader's document: no memo they may view")
	}

	if err := svc.SaveSettings(context.Background(), Settings{TokenRate: 120, GuestRate: 60}); err != nil {
		t.Fatal(err)
	}
	if a := get(t, mux, "/api/v1/openapi.json", ""); a.status != http.StatusUnauthorized {
		t.Errorf("without a token, not allowed: %d", a.status)
	}
	if security := get(t, mux, "/api/v1/openapi.json", "Bearer "+makeToken(t, svc, 3, 0)).json["security"].([]any); len(security) != 1 {
		t.Errorf("security, a token only: %v", security)
	}
}

// The administrator's document (the session's, not a token's) and the
// reference page showing it; nobody else gets them.
func TestAdminReference(t *testing.T) {
	st := newMemStore()
	c, _, cookies := testController(t, st, true)
	w := httptest.NewRecorder()
	c.OpenAPI(w, adminGet(manifest.AdminPath+"/openapi.json", cookies))
	var doc map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %v %.300s", w.Code, err, w.Body)
	}
	if doc["components"].(map[string]any)["schemas"].(map[string]any)["Content.memo"] == nil || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("the administrator's document: %v %v", keys(doc["components"].(map[string]any)["schemas"].(map[string]any)), w.Header())
	}

	w = httptest.NewRecorder()
	c.Reference(w, adminGet(manifest.AdminPath+"/reference", cookies))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-openapi-url="`+manifest.AdminPath+`/openapi.json"`) ||
		!strings.Contains(w.Body.String(), "/static/modules/content_api/swagger-ui/swagger-ui-bundle.min.js") {
		t.Errorf("the page: %d %.500s", w.Code, w.Body)
	}

	c, _, cookies = testController(t, st, false)
	for _, h := range []http.HandlerFunc{c.OpenAPI, c.Reference} {
		w = httptest.NewRecorder()
		h(w, adminGet(manifest.AdminPath+"/reference", cookies))
		if w.Code != http.StatusForbidden {
			t.Errorf("without the permission: %d", w.Code)
		}
	}
}

// adminGet - a GET of path with the session's cookies.
func adminGet(path string, cookies []*http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

// checkRefs - every "$ref" in doc names a component there.
func checkRefs(t *testing.T, doc map[string]any) {
	t.Helper()
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if r, ok := v["$ref"].(string); ok {
				var at any = doc
				for _, part := range strings.Split(strings.TrimPrefix(r, "#/"), "/") {
					m, _ := at.(map[string]any)
					at = m[part]
				}
				if at == nil {
					t.Errorf("$ref %s names nothing", r)
				}
			}
			for _, sub := range v {
				walk(sub)
			}
		case []any:
			for _, sub := range v {
				walk(sub)
			}
		}
	}
	walk(doc)
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
