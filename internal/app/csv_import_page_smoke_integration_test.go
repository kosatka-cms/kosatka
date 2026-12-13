//go:build dbintegration

package app

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// TestCSVImportPage - a table imported on its page, step by step, as the
// browser does: the sample has the type's fields; the columns find their
// places, the choices are kept for the next table; the check tells what
// would change and changes nothing; the import brings the rows, those with
// mistakes can be downloaded; the same codes in the next table change
// their items.
func TestCSVImportPage(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		testEventType(t, database.ClientFor(db.DB))
		page := importkit.PagePath("csv")
		for _, path := range []string{page, page + "/sample?type=event", page + "/rows?kind=new", page + "/failed"} {
			if code, _ := s.get(path); code == http.StatusOK {
				t.Errorf("a guest sees %s", path)
			}
		}
		s.signIn()
		csrf := s.csrf(page)
		count := func(query string) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(query).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		has := func(body string, wants ...string) {
			t.Helper()
			for _, want := range wants {
				if !strings.Contains(body, want) {
					t.Errorf("the page has no %q:\n%s", want, body)
				}
			}
		}
		post := func(path string, form url.Values) {
			t.Helper()
			form.Set("csrf_token", csrf)
			if resp := s.post(path, form); resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("POST %s: %d", path, resp.StatusCode)
			}
		}
		// upload - the file's step sent without a script: the columns' page.
		upload := func(name, table string) string {
			t.Helper()
			resp := s.postUploads(page+"/columns", url.Values{"csrf_token": {csrf}, "step": {"file"}, "type": {"event"}}, []upload{{"file", name, table}})
			if resp.StatusCode != http.StatusSeeOther || !strings.HasSuffix(resp.Header.Get("Location"), "?step=columns") {
				t.Fatalf("the file's step: %d %s", resp.StatusCode, resp.Header.Get("Location"))
			}
			_, body := s.get(page + "?step=columns")
			return body
		}
		wait := func() string {
			t.Helper()
			for range 300 {
				_, status := s.get(page + "/status")
				if strings.Contains(status, `"running":false`) {
					_, body := s.get(page)
					return body
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("the run didn't end")
			return ""
		}

		_, body := s.get(page)
		has(body, "Import from CSV", "What the rows become", `<option value="event">Event</option>`, "Download a sample")
		if code, sample := s.get(page + "/sample?type=event"); code != http.StatusOK || !strings.HasPrefix(sample, "\ufeffTitle,") || !strings.Contains(sample, ",Price,") {
			t.Errorf("the sample: %d %q", code, sample)
		}
		if code, body := s.get(page + "/sample?type=nope"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "There is no content type") {
			t.Errorf("a sample of no type: %d", code)
		}
		if code, _ := s.get(page + "/failed"); code != http.StatusNotFound {
			t.Errorf("the rows of no import: %d", code)
		}

		// Signs instead of letters: read another way.
		body = upload("events.csv", "Code;Title;Date;Cost;Note\nK-1;Winter fair;17.01.2027;1 200,50;x\nK-2;Spring fair;31.02.2027;5;\nK-3;Concert;01.03.2027;7;\n")
		has(body, "events.csv", "Event · 3 rows, 5 columns", `<option value="title" data-hint="" data-required selected>Title</option>`, `data-import-column="Cost" class="is-off"`, "<span>17.01.2027</span>", "Will stay empty:")
		post(page+"/columns", url.Values{"delimiter": {","}, "column": {"Cost"}, "target": {"field_price"}})
		_, body = s.get(page + "?step=columns")
		has(body, "Event · 3 rows, 1 column<")
		post(page+"/columns", url.Values{"delimiter": {""}, "column": {"Cost"}, "target": {"field_price"}})

		nodes := count(`SELECT COUNT(*) FROM nodes`)
		columns := url.Values{"delimiter": {""}, "encoding": {""}, "month-first": {"false"}, "key": {"Code"}, "publish": {"true"}, "no-new-terms": {"false"}, "separator": {","},
			"has-clear-empty": {"1"}, "has-recreate": {"1"},
			"column": {"Code", "Title", "Date", "Cost", "Note"}, "target": {"field_code", "title", "field_date", "field_price", ""}}
		post(page+"/check", columns)
		body = wait()
		has(body, "To be added: 2, changed: 0", "Rows with mistakes", "Spring fair", "is not a date", "Winter fair", "K-1 · 1200.50 EUR · 2027-01-17", `action="`+page+`/run"`)
		if n := count(`SELECT COUNT(*) FROM nodes`); n != nodes {
			t.Errorf("the check changed the site: %d nodes, were %d", n, nodes)
		}
		if code, rows := s.get(page + "/rows?kind=new&from=1"); code != http.StatusOK || !strings.Contains(rows, "Concert") || strings.Contains(rows, "Winter fair") {
			t.Errorf("the rows from the second on: %d\n%s", code, rows)
		}
		if code, _ := s.get(page + "/rows?kind=new&from=5"); code != http.StatusNotFound {
			t.Errorf("no such rows: %d", code)
		}

		post(page+"/run", url.Values{})
		body = wait()
		has(body, ">Imported</h2>", "<dd>2</dd>", "Correct the rows with mistakes", `href="`+page+`/failed"`)
		if strings.Contains(body, "published yet") {
			t.Error("the published items are called unpublished")
		}
		if n := count(`SELECT COUNT(*) FROM nodes WHERE status = 1 AND title IN ('Winter fair', 'Concert')`); n != 2 {
			t.Errorf("%d items published, want 2", n)
		}
		code, failed := s.get(page + "/failed")
		if code != http.StatusOK || !strings.Contains(failed, "K-2;Spring fair;31.02.2027;5;;") || strings.Contains(failed, "Winter") {
			t.Errorf("the rows not imported: %d %q", code, failed)
		}
		if n := count(`SELECT COUNT(*) FROM action_log WHERE type = 'import.run'`); n != 1 {
			t.Errorf("the action log has %d imports, want 1", n)
		}

		// The next table: the places and the settings as chosen; the code
		// finds its item.
		body = upload("next.csv", "Title,Cost,Code,Date\nWinter fair,900,K-1,17.01.2027\n")
		has(body, `<option value="Code" selected>Code</option>`, `name="publish" id="import-publish-1" value="true" checked`)
		for _, name := range []string{"field_code", "field_price"} {
			if !strings.Contains(body, `<option value="`+name+`"`) || !selected(body, name) {
				t.Errorf("%s isn't chosen as before", name)
			}
		}
		columns["column"], columns["target"] = []string{"Title", "Cost", "Code", "Date"}, []string{"title", "field_price", "field_code", "field_date"}
		post(page+"/check", columns)
		has(wait(), "To be added: 0, changed: 1", "<del>1200.5</del>", "<ins>900</ins>")
		post(page+"/reset", url.Values{})
		_, body = s.get(page)
		if strings.Contains(body, "next.csv") {
			t.Error("the table is kept after a reset")
		}
		s.checkLog()
	})
}

// selected - whether the option value of a select on the page is chosen.
func selected(body, value string) bool {
	for _, part := range strings.Split(body, `<option value="`+value+`"`)[1:] {
		if tag, _, _ := strings.Cut(part, ">"); strings.HasSuffix(tag, " selected") {
			return true
		}
	}
	return false
}
