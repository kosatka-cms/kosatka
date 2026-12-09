package contentapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// A page of the list: the reader's types when none asked for, the
// parameters as the query's conditions, the page and its size; where the
// page is (meta) and the pages next to it (links), the request's other
// parameters kept.
func TestAPIList(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60, Exclude: map[string][]string{"film": {"subtitle"}}}
	api, svc, content := testAPI(st)
	content.total = 45
	mux := apiMux(t, api)

	a := get(t, mux, "/api/v1/content", "")
	if a.status != http.StatusOK {
		t.Fatalf("%d %s", a.status, a.body)
	}
	if q := content.query; !slices.Equal(q.Types, []string{"film"}) || q.Limit != DefaultPerPage || q.Offset != 0 || content.last.User != nil {
		t.Errorf("a guest's list: %+v as %+v", q, content.last.User)
	}
	if content.last.Exclude["film"][0] != "subtitle" {
		t.Errorf("the fields left out: %v", content.last.Exclude)
	}
	if data := a.json["data"].([]any); len(data) != DefaultPerPage {
		t.Errorf("%d items", len(data))
	}
	meta, links := a.json["meta"].(map[string]any), a.json["links"].(map[string]any)
	if meta["page"] != 1.0 || meta["per_page"] != 20.0 || meta["total"] != 45.0 || meta["pages"] != 3.0 {
		t.Errorf("meta: %v", meta)
	}
	if links["next"] != "http://example.com/api/v1/content?page=2" || links["prev"] != nil {
		t.Errorf("links: %v", links)
	}

	token := "Bearer " + makeToken(t, svc, 3, 0)
	a = get(t, mux, "/api/v1/content?type=memo,film&ids=7,9&term=30&author=5&langcode=en&promote=true&sticky=0"+
		"&updated_since=2026-12-01T10:00:00%2B03:00&sort=title,-id&page=3&per_page=20", token)
	if a.status != http.StatusOK {
		t.Fatalf("%d %s", a.status, a.body)
	}
	q := content.query
	since := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	if !slices.Equal(q.Types, []string{"memo", "film"}) || !slices.Equal(q.IDs, []int{7, 9}) || !slices.Equal(q.TermIDs, []int{30}) ||
		q.AuthorID != 5 || q.Langcode != "en" || q.Promote == nil || !*q.Promote || q.Sticky == nil || *q.Sticky || !q.UpdatedSince.Equal(since) ||
		!slices.Equal(q.Sort, []modulekit.ContentSort{{Field: modulekit.ContentSortTitle}, {Field: modulekit.ContentSortID, Desc: true}}) ||
		q.Limit != 20 || q.Offset != 40 || content.last.User == nil {
		t.Errorf("a reader's list: %+v", q)
	}
	links = a.json["links"].(map[string]any)
	if links["next"] != nil || !strings.Contains(links["prev"].(string), "page=2") || !strings.Contains(links["prev"].(string), "type=memo%2Cfilm") {
		t.Errorf("the last page's links: %v", links)
	}
	if data := a.json["data"].([]any); len(data) != 5 {
		t.Errorf("the last page: %d items", len(data))
	}

	// Past the last page: none, the previous - the last.
	a = get(t, mux, "/api/v1/content?page=9", "")
	if data := a.json["data"].([]any); len(data) != 0 || !strings.HasSuffix(a.json["links"].(map[string]any)["prev"].(string), "page=3") {
		t.Errorf("past the last page: %s", a.body)
	}
	// A date: its start in the site's time zone.
	get(t, mux, "/api/v1/content?updated_since=2026-12-01", "")
	if !content.query.UpdatedSince.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a date: %v", content.query.UpdatedSince)
	}
}

// A parameter not as the list takes it: 400 saying which; a type the
// reader may not view is as unknown as a missing one.
func TestAPIListBadRequest(t *testing.T) {
	st := newMemStore()
	st.settings = &Settings{GuestRead: true, TokenRate: 120, GuestRate: 60}
	api, _, content := testAPI(st)
	mux := apiMux(t, api)
	for query, want := range map[string]string{
		"type=memo":       `type: no content type "memo"`,
		"type=film,quote": `type: no content type "quote"`,
		"ids=7,x":         "ids:",
		"ids=" + strings.Repeat("1,", MaxPerPage) + "1": "ids: at most",
		"term=0":                  "term:",
		"author=me":               "author:",
		"promote=yes":             "promote:",
		"updated_since=yesterday": "updated_since:",
		"sort=views":              "sort:",
		"sort=-created,+title":    "sort:",
		"page=0":                  "page:",
		"per_page=51":             "per_page:",
		"per_page=x":              "per_page:",
	} {
		content.query = nil
		a := get(t, mux, "/api/v1/content?"+query, "")
		msg, _ := a.json["error"].(map[string]any)["message"].(string)
		if a.status != http.StatusBadRequest || a.errorCode() != codeBadRequest || !strings.HasPrefix(msg, want) || content.query != nil {
			t.Errorf("%s: %d %s, want 400 %q", query, a.status, a.body, want)
		}
	}
}
