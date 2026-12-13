//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/tableimport"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestCSVImport - a table as "app import csv" brings it: a Windows-1251
// one of a Russian site, its columns by their names; a dry run tells and
// changes nothing; the mistakes' rows are skipped, told and written to a
// file that, corrected, is imported; the same table again changes nothing,
// a changed one - what it changes; an item made by hand is known by its
// code; one deleted on the site stays deleted unless asked; a table
// without a key is added once.
func TestCSVImport(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSiteOpts(t, db, siteOptions{}, "en")
		ctx, client := context.Background(), database.ClientFor(db.DB)
		testEventType(t, client)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(query), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		dir := t.TempDir()
		// file writes a table; run imports it.
		file := func(name, text string) string {
			t.Helper()
			name = filepath.Join(dir, name)
			if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			return name
		}
		run := func(t *testing.T, args ...string) (string, error) {
			t.Helper()
			r, code := parseImport(tableimport.Source("csv_import"), args, io.Discard)
			if r == nil {
				t.Fatalf("the flags %v: exit %d", args, code)
			}
			var out bytes.Buffer
			err := r.exec(ctx, db.DB, db.Dialect, client, http.DefaultClient, &out)
			return out.String(), err
		}
		// must - a run that ends well and tells all of want.
		must := func(t *testing.T, args []string, want ...string) string {
			t.Helper()
			out, err := run(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Errorf("%v: the output has no %q:\n%s", args, w, out)
				}
			}
			return out
		}

		must(t, []string{"-type", "event", "-fields"}, "field_date:end_time", "Date: end time (time)", "(list; one of: Any, Adults)", "(taxonomy; several values)", "Title (text; required)")
		for _, tc := range []struct {
			want string
			args []string
		}{
			{"which content type", []string{"x.csv"}},
			{`no content type "nope"`, []string{"-type", "nope", file("a.csv", "Title\nA\n")}},
			{"one table", []string{"-type", "event"}},
			{"No column goes to the title", []string{"-type", "event", file("code.csv", "Code\nA\n")}},
			{"workbook", []string{"-type", "event", file("a.xlsx", "PK\x03\x04...")}},
			{"over the table itself", []string{"-type", "event", "-failed", filepath.Join(dir, "a.csv"), filepath.Join(dir, "a.csv")}},
		} {
			if out, err := run(t, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v: %v, want %q\n%s", tc.args, err, tc.want, out)
			}
		}

		// One made by hand, known by its code.
		must(t, []string{"-type", "event", file("hand.csv", "Title,Code,Date,Price\nOld concert,K-3,2027-03-01,7\n")}, "added: 1 (not published: 1)", "has no key")
		if n := count(`SELECT COUNT(*) FROM import_items WHERE source = 'csv event' AND kind = 'line'`); n != 1 {
			t.Errorf("its record: %d", n)
		}
		// Added once: again, and with a row more.
		must(t, []string{"-type", "event", file("hand.csv", "Title,Code,Date,Price\nOld concert,K-3,2027-03-01,7\nOther,,2027-03-02,\n")}, "added: 1 (not published: 1)", "left as they are: 1")

		// A column decides for each row.
		must(t, []string{"-type", "event", file("published.csv", "Title,Date,Published\nOpen,2027-03-03,yes\nClosed,2027-03-04,no\n")}, "added: 2 (not published: 1)")

		text, err := charmap.Windows1251.NewEncoder().String(strings.Join([]string{
			"Код;Title;Date;Date: time;Price;City;Примечание",
			"K-1;Зимняя ярмарка;17.01.2027;19:00;1 200,50;Рига;раз",
			"K-2;Весенняя ярмарка;17.13.2027;;from 5;Рига;",
			"K-3;Концерт;01.03.2027;;7;Riga;",
			";Без кода;01.03.2027;;;;",
			"k-1;Снова;01.03.2027;;;;",
		}, "\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		failed := filepath.Join(dir, "failed.csv")
		table := file("afisha.csv", text)
		args := []string{"-type", "event", "-key", "Код", "-map", "Код=field_code", "-encoding", "windows-1251", "-failed", failed}
		nodes, records := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM import_items`)
		told := []string{"windows-1251", `separated by ";"`, "field_code (Code), the key", "Примечание  not imported", "rows: 5", "added: 1 (not published: 1)", "changed: 1", "skipped, with mistakes: 3",
			`row 3 "Весенняя ярмарка": Price: "from 5" is not a number; Date: "17.13.2027" is not a date`, `row 5 "Без кода": the key, "Код", is empty`, `row 6 "Снова": the key "k-1" is in row 2 already`,
			`row 4 "Концерт": Title: Old concert -> Концерт; City: - -> Riga`, "new terms: 1 (Рига)"}
		must(t, append([]string{"-dry-run"}, append(args, table)...), append(told, "Dry run: nothing was changed.")...)
		if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM import_items`) != records {
			t.Error("the dry run changed the site")
		}
		must(t, append(args, table), told...)
		if n := count(`SELECT COUNT(*) FROM nodes`); n != nodes+1 {
			t.Errorf("%d items added, want 1: K-3 is the one made by hand", n-nodes)
		}

		// The rows with mistakes, corrected.
		data, err := os.ReadFile(failed)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(data); !strings.HasPrefix(got, "\ufeffКод;Title;Date;Date: time;Price;City;Примечание;Why it wasn't imported\nK-2;Весенняя ярмарка;17.13.2027;;from 5;Рига;;\"Price: ") {
			t.Errorf("the rows with mistakes:\n%s", got)
		}
		corrected := file("corrected.csv", strings.NewReplacer("17.13.2027", "17.03.2027", "from 5", "5").Replace(string(data)))
		must(t, []string{"-type", "event", "-key", "Код", "-map", "Код=Code", "-publish", corrected}, "added: 1", "skipped, with mistakes: 2", "Why it wasn't imported  not imported")
		if code, page := s.get("/event/vesennyaya-yarmarka"); code != 200 && count(`SELECT COUNT(*) FROM nodes WHERE title = 'Весенняя ярмарка' AND status = 1`) != 1 {
			t.Errorf("the published item: %d\n%s", code, page)
		}

		// The same table again; a changed price.
		must(t, append(args, table), "added: 0", "changed: 0", "left as they are: 2", "skipped, with mistakes: 3")
		changed, _ := charmap.Windows1251.NewDecoder().String(text)
		changed = strings.Replace(changed, "1 200,50", "900", 1)
		must(t, append(args[:len(args)-4:len(args)-4], file("changed.csv", changed)), "utf-8", "changed: 1", `row 2 "Зимняя ярмарка": Price: 1200.5 -> 900`)
		if n := count(`SELECT COUNT(*) FROM node_revisions r JOIN nodes n ON n.id = r.node_id WHERE n.title = 'Зимняя ярмарка'`); n != 2 {
			t.Errorf("its versions: %d, want 2", n)
		}

		// Deleted on the site.
		if _, err := db.DB.Exec(`DELETE FROM nodes WHERE title IN ('Зимняя ярмарка', 'Other')`); err != nil {
			t.Fatal(err)
		}
		short := file("short.csv", "Код;Title;Date\nK-1;Зимняя ярмарка;17.01.2027\n")
		must(t, append(args[:len(args)-4:len(args)-4], short), "added: 0", "deleted on the site, not added again: 1 (rows 2)")
		must(t, append(args[:len(args)-4:len(args)-4], "-recreate", short), "added: 1 (not published: 1)")
		must(t, []string{"-type", "event", filepath.Join(dir, "hand.csv")}, "deleted on the site, not added again: 1 (rows 3)", "left as they are: 1")
		if n := count(`SELECT COUNT(*) FROM nodes WHERE title = 'Концерт'`); n != 1 {
			t.Error("a table without a key changed an item it added before")
		}
		s.checkLog()
	})
}
