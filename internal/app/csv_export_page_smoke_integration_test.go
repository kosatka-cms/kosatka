//go:build dbintegration

package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// TestCSVExportPage - the items of a type exported on the page: for those
// with full access only; the columns of the type chosen with an example of
// each, how many rows there will be; the file is the table the command
// writes, the columns and the items as chosen; a table that can't be made
// is told on the page. The import's first step and the menu lead there.
func TestCSVExportPage(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		site := serveSite(t, db)
		s := csvSite{t, db, database.ClientFor(db.DB), t.TempDir()}
		testEventType(t, s.client)
		s.load([]string{"-publish", s.file("new.csv", "Title,Date,Price,City\nWinter fair,2027-01-17 19:00,1200.5,Riga\n=1+1 fair,2027-02-01,,\n")}, "added: 2")
		s.load([]string{s.file("draft.csv", "Title,Date\nSpring fair,2027-04-01\n")}, "added: 1")

		page := importkit.ExportPagePath("csv")
		file := page + "/file?type=event"
		for _, path := range []string{page, file} {
			if code, _ := site.get(path); code == http.StatusOK {
				t.Errorf("a guest sees %s", path)
			}
		}
		site.signIn()
		has := func(body string, wants ...string) {
			t.Helper()
			for _, want := range wants {
				if !strings.Contains(body, want) {
					t.Errorf("the page has no %q:\n%s", want, body)
				}
			}
		}
		code, body := site.get(page + "?type=event")
		if code != http.StatusOK {
			t.Fatalf("the page: %d\n%s", code, body)
		}
		has(body, "Export to CSV", `<option value="event" selected>Event</option>`, "Rows: 3, columns: ", `value="published" data-count="2"`, `value="unpublished" data-count="1"`,
			`Example: <span class="admin-export-item">Winter fair</span>`, "events/winter-fair", "1200.5", `"Components" (components aren&#39;t a text)`, `action="`+page+`/file"`, `href="`+importkit.PagePath("csv")+`"`)
		if code, body = site.get(page); code != http.StatusOK || !strings.Contains(body, "Download the table") {
			t.Errorf("the page of the first type: %d", code)
		}
		if code, body = site.get(importkit.PagePath("csv")); code != http.StatusOK {
			t.Errorf("the import's page: %d", code)
		}
		has(body, `href="`+page+`?type=`, `href="`+page+`"`)
		if code, body = site.get(page + "?type=nope"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "There is no content type") {
			t.Errorf("the page of no type: %d", code)
		}

		// The file is what the command writes.
		resp, err := site.client.Get(site.base + file)
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") ||
			!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment; filename*=UTF-8''event-20") {
			t.Fatalf("the file: %d %v, %v", resp.StatusCode, resp.Header, err)
		}
		written, _, err := s.export("-type", "event")
		if err != nil {
			t.Fatal(err)
		}
		if string(text) != written {
			t.Errorf("the page's table:\n%s\nthe command's:\n%s", text, written)
		}
		_, some := site.get(file + "&only=published&column=path&column=title&column=field_price")
		rows, columns := s.table(some)
		if got := strings.Join(columns, ","); got != "Title,Address,Price" {
			t.Errorf("the columns chosen: %s", got)
		}
		if len(rows) != 2 || rows["Winter fair"]["Price"] != "1200.5" || rows["Winter fair"]["Address"] != "events/winter-fair" {
			t.Errorf("the published ones: %v", rows)
		}
		_, only := site.get(file + "&column=path")
		if !strings.HasPrefix(only, "\ufeffAddress\n") {
			t.Errorf("the address alone: %q", only)
		}

		// Brought back as it is, it changes nothing.
		s.load([]string{s.file("back.csv", string(text))}, "added: 0", "changed: 0")

		// What can't be exported is told; the choice stays.
		code, body = site.get(file + "&only=old&column=path&column=title")
		if code != http.StatusUnprocessableEntity {
			t.Errorf("items of no kind: %d", code)
		}
		has(body, `is neither`, "Rows: 3, columns: 2")
		if code, _ = site.get(page + "/file?type=nope"); code != http.StatusUnprocessableEntity {
			t.Errorf("the table of no type: %d", code)
		}
		if code, _ = site.get(importkit.ExportPagePath("wordpress")); code != http.StatusNotFound {
			t.Errorf("the export of a source that has none: %d", code)
		}
		site.checkLog()
	})
}
