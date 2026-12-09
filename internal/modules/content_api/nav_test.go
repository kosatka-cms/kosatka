package contentapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// withLanguages - an English site with German at /de/.
func withLanguages(t *testing.T) {
	t.Helper()
	testkit.WithModules(t, map[string]bool{"languages": true})
	modulekit.SetLanguagesSwitch("languages")
	modulekit.ApplySiteLanguages("en", []modulekit.SiteLanguage{{Code: "de", Prefix: "de"}})
	t.Cleanup(func() {
		modulekit.ApplySiteLanguages("en", nil)
		modulekit.SetLanguagesSwitch("")
	})
}

// The vocabularies; a part of a vocabulary's terms (by 100 at most 500),
// where it is and the parts next to it; a term in the language asked
// for; a missing vocabulary or term - 404; a language not of the site's,
// a limit over the most - 400.
func TestAPITaxonomy(t *testing.T) {
	withLanguages(t)
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, _, content := testAPI(st)
	mux := apiMux(t, api)

	a := get(t, mux, "/api/v1/vocabularies", "")
	if data, _ := a.json["data"].([]any); a.status != http.StatusOK || len(data) != 1 || data[0].(map[string]any)["term_pages"] != true {
		t.Errorf("vocabularies: %d %s", a.status, a.body)
	}

	a = get(t, mux, "/api/v1/vocabularies/2/terms", "")
	meta, links := a.json["meta"].(map[string]any), a.json["links"].(map[string]any)
	if data := a.json["data"].([]any); len(data) != DefaultTermsLimit || data[0].(map[string]any)["id"] != 100.0 {
		t.Errorf("the first part: %d terms", len(data))
	}
	if meta["limit"] != 100.0 || meta["offset"] != 0.0 || meta["count"] != 100.0 || meta["total"] != 250.0 ||
		links["next"] != "http://example.com/api/v1/vocabularies/2/terms?limit=100&offset=100" || links["prev"] != nil {
		t.Errorf("the first part: %v %v", meta, links)
	}
	if content.last.Lang != "" {
		t.Errorf("no language asked for: %q", content.last.Lang)
	}

	a = get(t, mux, "/api/v1/vocabularies/2/terms?langcode=de&limit=500&offset=200", "")
	meta, links = a.json["meta"].(map[string]any), a.json["links"].(map[string]any)
	if data := a.json["data"].([]any); len(data) != 50 || data[0].(map[string]any)["id"] != 300.0 || meta["count"] != 50.0 || links["next"] != nil ||
		links["prev"] != "http://example.com/api/v1/vocabularies/2/terms?langcode=de&limit=500&offset=0" {
		t.Errorf("the last part: %v %v", meta, links)
	}
	if content.last.Lang != "de" {
		t.Errorf("German asked for: %q", content.last.Lang)
	}
	a = get(t, mux, "/api/v1/vocabularies/2/terms?offset=900", "")
	if data := a.json["data"].([]any); a.status != http.StatusOK || len(data) != 0 {
		t.Errorf("past the end: %d %s", a.status, a.body)
	}

	a = get(t, mux, "/api/v1/terms/101?langcode=de", "")
	if a.status != http.StatusOK || a.json["data"].(map[string]any)["name"] != "Marvel (de)" {
		t.Errorf("a term in German: %d %s", a.status, a.body)
	}

	for path, want := range map[string]int{
		"/api/v1/vocabularies/9/terms":           http.StatusNotFound,
		"/api/v1/vocabularies/x/terms":           http.StatusNotFound,
		"/api/v1/terms/5":                        http.StatusNotFound,
		"/api/v1/terms/0":                        http.StatusNotFound,
		"/api/v1/terms/101?langcode=fr":          http.StatusBadRequest,
		"/api/v1/vocabularies/2/terms?limit=501": http.StatusBadRequest,
		"/api/v1/vocabularies/2/terms?offset=-1": http.StatusBadRequest,
	} {
		a := get(t, mux, path, "")
		if a.status != want || (want == http.StatusNotFound) != (a.errorCode() == codeNotFound) {
			t.Errorf("%s: %d %s, want %d", path, a.status, a.body, want)
		}
	}
	if a := get(t, mux, "/api/v1/terms/101?langcode=fr", ""); !strings.Contains(a.body, "en, de") {
		t.Errorf("the site's languages not named: %s", a.body)
	}
}

// The menus; a menu as its reader sees it (a guest - fewer links) in the
// language asked for; a missing one - 404.
func TestAPIMenus(t *testing.T) {
	withLanguages(t)
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, svc, content := testAPI(st)
	mux := apiMux(t, api)

	a := get(t, mux, "/api/v1/menus", "")
	if data, _ := a.json["data"].([]any); a.status != http.StatusOK || len(data) != 1 || data[0].(map[string]any)["name"] != "main" {
		t.Errorf("menus: %d %s", a.status, a.body)
	}

	a = get(t, mux, "/api/v1/menus/main?langcode=de", "")
	menu, _ := a.json["data"].(map[string]any)
	if items, _ := menu["items"].([]any); a.status != http.StatusOK || len(items) != 1 || content.last.User != nil || content.last.Lang != "de" {
		t.Errorf("a guest's menu: %d %s, as %+v", a.status, a.body, content.last)
	}
	a = get(t, mux, "/api/v1/menus/main", "Bearer "+makeToken(t, svc, 3, 0))
	if items := a.json["data"].(map[string]any)["items"].([]any); len(items) != 2 || content.last.User == nil || content.last.User.ID != 3 {
		t.Errorf("the reader's menu: %s, as %+v", a.body, content.last.User)
	}
	if a := get(t, mux, "/api/v1/menus/footer", ""); a.status != http.StatusNotFound || a.errorCode() != codeNotFound {
		t.Errorf("a missing menu: %d %s", a.status, a.body)
	}
	if a := get(t, mux, "/api/v1/menus/main?langcode=xx", ""); a.status != http.StatusBadRequest {
		t.Errorf("a language not of the site's: %d %s", a.status, a.body)
	}

	st.settings.GuestRead = false
	_ = svc.SaveSettings(t.Context(), *st.settings)
	if a := get(t, mux, "/api/v1/menus/main", ""); a.status != http.StatusUnauthorized {
		t.Errorf("no token on a site not read without one: %d %s", a.status, a.body)
	}
}
