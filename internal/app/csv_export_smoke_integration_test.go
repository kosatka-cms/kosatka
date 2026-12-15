//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/tableimport"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// csvSite - "app import csv" and "app export csv" on a site's database.
type csvSite struct {
	t      *testing.T
	db     testdb.DB
	client *generated.Client
	dir    string
}

// file writes a table to import.
func (s csvSite) file(name, text string) string {
	s.t.Helper()
	name = filepath.Join(s.dir, name)
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return name
}

// load imports a table of events; the output has all of want.
func (s csvSite) load(args []string, want ...string) string {
	s.t.Helper()
	return s.loadType("event", args, want...)
}

// loadType imports a table of a type's items; the output has all of want.
func (s csvSite) loadType(typ string, args []string, want ...string) string {
	s.t.Helper()
	r, code := parseImport(tableimport.Source("csv_import"), append([]string{"-type", typ}, args...), io.Discard)
	if r == nil {
		s.t.Fatalf("the flags %v: exit %d", args, code)
	}
	var out bytes.Buffer
	if err := r.exec(context.Background(), s.db.DB, s.db.Dialect, s.client, outbound.Downloads(time.Minute), &out); err != nil {
		s.t.Fatalf("%v: %v\n%s", args, err, out.String())
	}
	for _, w := range want {
		if !strings.Contains(out.String(), w) {
			s.t.Errorf("%v: the output has no %q:\n%s", args, w, out.String())
		}
	}
	return out.String()
}

// export runs the export: what it wrote to the output and told.
func (s csvSite) export(args ...string) (out, told string, err error) {
	s.t.Helper()
	r, code := parseExport(tableimport.Source("csv_import"), args, io.Discard)
	if r == nil {
		s.t.Fatalf("the flags %v: exit %d", args, code)
	}
	var w, says bytes.Buffer
	err = r.exec(context.Background(), s.db.DB, s.db.Dialect, s.client, &w, &says)
	return w.String(), says.String(), err
}

// table - an export's rows by their title, each cell by its column's name;
// and the columns.
func (s csvSite) table(text string) (map[string]map[string]string, []string) {
	s.t.Helper()
	text, ok := strings.CutPrefix(text, "\ufeff")
	if !ok {
		s.t.Error("the table has no mark of its encoding")
	}
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		s.t.Fatalf("%v\n%s", err, text)
	}
	out := map[string]map[string]string{}
	for _, row := range rows[1:] {
		cells := map[string]string{}
		for i, cell := range row {
			cells[rows[0][i]] = cell
		}
		out[cells["Title"]] = cells
	}
	return out, rows[0]
}

// terms adds to the vocabulary "Cities" the terms by their addresses; a
// term's parent is named by the address before the last "/".
func (s csvSite) terms(names [][2]string) {
	s.t.Helper()
	ctx, now := context.Background(), time.Now()
	vid, err := s.client.TaxonomyVocabulary.Query().FirstID(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	ids := map[string]int{}
	for _, n := range names {
		c := s.client.TaxonomyTermData.Create().SetVid(vid).SetName(n[0]).SetSlug(n[1]).SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now)
		if parent, ok := ids[n[1][:strings.LastIndex(n[1], "/")]]; ok {
			c = c.SetParentID(parent)
		}
		term, err := c.Save(ctx)
		if err != nil {
			s.t.Fatalf("the term %s: %v", n[1], err)
		}
		ids[n[1]] = term.ID
	}
}

// exportTerms - two of one name under different parents, one with a comma,
// two of one name side by side.
var exportTerms = [][2]string{
	{"Old town", "cities/old-town"}, {"New town", "cities/new-town"},
	{"Market", "cities/old-town/market"}, {"Market", "cities/new-town/market"},
	{"Quay, east", "cities/quay-east"},
	{"Twin", "cities/twin"}, {"Twin", "cities/twin-2"},
}

// TestCSVExport - the items of a type as a table: each kind of field as the
// import reads it; brought back, it changes nothing - though cells that
// are empty empty, and nothing is downloaded; a cell corrected changes its
// field only; on another site it makes the same items, which export the
// same table; what isn't in it is told; nothing is left of a failed one.
func TestCSVExport(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		second := db.Another(t)
		outbound.SetAllowPrivate(true)
		t.Cleanup(func() { outbound.SetAllowPrivate(false) })
		ctx := context.Background()
		dir := t.TempDir()

		first := serveSiteOpts(t, db, siteOptions{}, "en")
		s := csvSite{t, db, database.ClientFor(db.DB), dir}
		testEventType(t, s.client)
		s.terms(exportTerms)
		from, _ := testItemSite(t)
		s.load([]string{"-publish", s.file("new.csv", strings.Join([]string{
			"Title,Date,Date: end,Date: end time,About,Code,Price,Day,Free,Age,City,Tour,Host,Site,Site: link title,Place,Place: address,Stops,Stops: address,Email,Phone,Photo,Photo: alternative text,Programme,Sticky,Page title,Description (meta description),Creation date",
			`Winter fair,2027-01-17 19:00,2027-01-18,1:30,"Stalls.

Music, ""tea"" & <3",W-1,1200.5,2027-01-18,no,Adults,cities/old-town/market,"Riga, cities/new-town/market, cities/quay-east, cities/twin-2",admin,https://example.com/fair?a=1,The fair,"56.9496, 24.1052","Dome square, 1","56.95\, 24.11, 57\, 24","First\, east, ",fair@example.com,+371 20000000,"` + from + `/a.png, ` + from + `/b.png","Stalls, Music\, dance",` + from + `/programme.txt,yes,The winter fair,Stalls and music,2026-12-05 10:30`,
			"=1+1 fair,2027-02-01,,,-5,'-1,1.125,,yes,Any,,,,,,,,,,,,,,,,,,",
			"Spring fair,2027-04-01,,,,,0,,,,,,,,,,,,,,,,,,,,,",
		}, "\n"))}, "added: 3")
		// What the admin may save and a table can't: the items' references,
		// a fair with no address of its own, one in the trash.
		related, err := s.client.Node.Query().All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		byTitle := map[string]*generated.Node{}
		for _, n := range related {
			byTitle[n.Title] = n
		}
		winter, formula := byTitle["Winter fair"].ID, byTitle["=1+1 fair"].ID
		s.load([]string{s.file("related.csv", "Address,Title,Related\nevents/spring-fair,Spring fair,\"Winter fair, /"+byTitle["=1+1 fair"].Slug+"\"\n")}, "changed: 1")
		if err := s.client.Node.UpdateOneID(formula).ClearSlug().Exec(ctx); err != nil {
			t.Fatal(err)
		}
		s.load([]string{s.file("trash.csv", "Title,Date\nGone fair,2027-05-01\n")}, "added: 1")
		if _, err := db.DB.Exec(db.Dialect.Rebind(`UPDATE nodes SET deleted_at = ? WHERE title = 'Gone fair'`), time.Now()); err != nil {
			t.Fatal(err)
		}

		// A text saved by the rules of its time: today's would change it.
		old := `<P class="lead">Music<br>dance</P><font color=red>free</font>`
		if _, err := db.DB.Exec(db.Dialect.Rebind(`UPDATE field_value_text SET value = ? WHERE record_id = ? AND value LIKE '%-5%'`), old, formula); err != nil {
			t.Fatal(err)
		}

		all, told, err := s.export("-type", "event", "-columns", "all")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Rows: 3, columns: ", `Not in the table: "Components" (components aren't a text).`} {
			if !strings.Contains(told, want) {
				t.Errorf("told nothing of %q:\n%s", want, told)
			}
		}
		rows, columns := s.table(all)
		files := regexp.MustCompile(regexp.QuoteMeta(first.base) + `/[^,"\\ ]+`)
		for column, want := range map[string]string{
			"Address": "events/winter-fair", "Author": "admin", "Creation date": "2026-12-05 10:30", "Published": "Yes", "On the front page": "No", "Sticky": "Yes",
			"Page title": "The winter fair", "Description (meta description)": "Stalls and music",
			"About": "<p>Stalls.</p><p>Music, &#34;tea&#34; &amp; &lt;3</p>", "Code": "W-1", "Price": "1200.5", "Date": "2027-01-17 19:00", "Date: end": "2027-01-18 01:30", "Day": "2027-01-18",
			"Free": "No", "Age": "Adults", "City": "Old town > Market", "Tour": `Riga, New town > Market, Quay\, east, cities/twin-2`, "Related": "", "Host": "admin",
			"Site": "https://example.com/fair?a=1", "Site: link title": "The fair", "Place": "56.9496, 24.1052", "Place: address": "Dome square, 1",
			"Stops": `56.95\, 24.11, 57\, 24`, "Stops: address": `First\, east, `, "Email": "fair@example.com", "Phone": "'+371 20000000",
			"Photo: alternative text": `Stalls, Music\, dance`,
		} {
			got, ok := rows["Winter fair"][column]
			if !ok || got != want {
				t.Errorf("%s: %q, want %q", column, got, want)
			}
		}
		if got := files.FindAllString(rows["Winter fair"]["Photo"]+" "+rows["Winter fair"]["Programme"], -1); len(got) != 3 {
			t.Errorf("the files' addresses: %q", rows["Winter fair"]["Photo"])
		}
		f := rows["'=1+1 fair"]
		if want := fmt.Sprintf("%s/node/%d", first.base, formula); f["Address"] != want || rows["Spring fair"]["Related"] != "/events/winter-fair, "+want {
			t.Errorf("an item without an address: %q, named %q", f["Address"], rows["Spring fair"]["Related"])
		}
		if f["Price"] != "1.13" || f["About"] != old || f["Code"] != "-1" || rows["Spring fair"]["Price"] != "0" {
			t.Errorf("the numbers: %v", f)
		}
		if slices.Contains(columns, "Components") || slices.Contains(columns, "Date: time") || slices.Contains(columns, "Place: latitude") {
			t.Errorf("the columns: %v", columns)
		}

		// The same table back.
		table := s.file("all.csv", all)
		updated := func() string {
			t.Helper()
			var out strings.Builder
			rows, err := db.DB.Query(`SELECT id, updated_at FROM nodes ORDER BY id`)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id int
				var at time.Time
				if err := rows.Scan(&id, &at); err != nil {
					t.Fatal(err)
				}
				fmt.Fprintln(&out, id, at.UTC())
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return out.String()
		}
		before := updated()
		nothing := []string{"path, the key", "added: 0", "changed: 0", "left as they are: 3"}
		for _, args := range [][]string{{"-dry-run", table}, {"-clear-empty", table}, {table}} {
			if out := s.load(args, nothing...); strings.Contains(out, "warning") || strings.Contains(out, "skipped") {
				t.Errorf("%v: %s", args, out)
			}
		}
		if after := updated(); after != before {
			t.Errorf("the items changed:\n%s\n%s", before, after)
		}

		// A cell corrected, a picture taken away, one row more.
		pictures := rows["Winter fair"]["Photo"]
		_, kept, _ := strings.Cut(pictures, ", ")
		if !strings.Contains(all, `"`+pictures+`"`) || kept == "" {
			t.Fatalf("the pictures: %q", pictures)
		}
		out := s.load([]string{s.file("price.csv", strings.Replace(all, ",1200.5,", ",1300,", 1))}, "changed: 1", "left as they are: 2", `"Winter fair": Price: 1200.5 -> 1300`)
		if !strings.HasSuffix(strings.TrimSpace(out), "-> 1300") {
			t.Errorf("more than the price changed:\n%s", out)
		}
		s.load([]string{s.file("photo.csv", "Address,Title,Photo\nevents/winter-fair,Winter fair,"+kept+"\n,Summer fair,\n")}, "changed: 1", "skipped, with mistakes: 1", "Date: ")
		var photos int
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT COUNT(*) FROM field_value_file_multi WHERE record_id = ?`), winter).Scan(&photos); err != nil || photos != 1 {
			t.Errorf("the pictures left: %d, %v", photos, err)
		}
		if strings.Contains(s.load([]string{"-dry-run", table}), "not downloaded") {
			t.Error("a picture taken away can't be read from the site itself")
		}

		// Which items and columns.
		for _, tc := range []struct {
			args   []string
			titles []string
			wide   int
		}{
			{[]string{"-type", "event", "-columns", "title, field_price"}, []string{"Winter fair", "'=1+1 fair", "Spring fair"}, 3},
			{[]string{"-type", "event", "-columns", "title", "-limit", "2"}, []string{"'=1+1 fair", "Spring fair"}, 2},
			{[]string{"-type", "event", "-columns", "title", "-limit", "20"}, []string{"Winter fair", "'=1+1 fair", "Spring fair"}, 2},
			{[]string{"-type", "event", "-columns", "title", "-only", "unpublished"}, nil, 2},
		} {
			text, _, err := s.export(tc.args...)
			if err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}
			got, columns := s.table(text)
			if len(got) != len(tc.titles) || len(columns) != tc.wide {
				t.Errorf("%v: %v", tc.args, text)
			}
			at := -1
			for _, title := range tc.titles {
				i := strings.Index(text, title+",")
				if i <= at {
					t.Errorf("%v: %q isn't in its place:\n%s", tc.args, title, text)
				}
				at = i
			}
		}
		if text, _, err := s.export("-type", "event"); err != nil || strings.Contains(text, "Author") || !strings.Contains(text, "Published") {
			t.Errorf("the usual columns: %v\n%s", err, text)
		}
		if text, _, err := s.export("-type", "event", "-fields"); err != nil || !strings.Contains(text, "field_date:end") || strings.Contains(text, "field_date:time") || strings.Contains(text, "old_path") {
			t.Errorf("the columns there may be: %v\n%s", err, text)
		}
		there := s.file("kept.csv", "as it was")
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{there}, "which content type"},
			{[]string{"-type", "nope", there}, `no content type "nope"`},
			{[]string{"-type", "event", "-columns", "title,nope", there}, `no column "nope"`},
			{[]string{"-type", "event", "-only", "new", there}, `"new"`},
		} {
			if _, _, err := s.export(tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v: %v, want %q", tc.args, err, tc.want)
			}
		}
		if data, err := os.ReadFile(there); err != nil || string(data) != "as it was" {
			t.Errorf("a failed export wrote over the file: %q, %v", data, err)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".export-*")); len(left) > 0 {
			t.Errorf("a failed export left %v", left)
		}

		// To another site: the files are still served where they were.
		static := httptest.NewServer(http.StripPrefix(paths.PublicFilesURL(), http.FileServer(http.Dir(paths.PublicFilesDir()))))
		defer static.Close()
		entity.SetSiteDomain(static.URL)
		moved := filepath.Join(dir, "moved.csv")
		// Its own address again: the second site hasn't its ID.
		if err := s.client.Node.UpdateOneID(formula).SetSlug("events/formula").Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if _, told, err := s.export("-type", "event", "-columns", "all", moved); err != nil || !strings.Contains(told, "Written to "+moved) {
			t.Fatalf("%v\n%s", err, told)
		}
		first.checkLog()
		first.stop()

		other := serveSiteOpts(t, second, siteOptions{}, "en")
		s2 := csvSite{t, second, database.ClientFor(second.DB), dir}
		testEventType(t, s2.client)
		s2.terms(exportTerms)
		for _, args := range [][]string{{"-dry-run", moved}, {moved}} {
			if out := s2.load(args, "added: 3"); strings.Contains(out, "skipped") || strings.Contains(out, "not downloaded") {
				t.Errorf("%v: %s", args, out)
			}
		}
		s2.load([]string{moved}, "added: 0", "changed: 0", "left as they are: 3")
		again, _, err := s2.export("-type", "event", "-columns", "all")
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(moved)
		if err != nil {
			t.Fatal(err)
		}
		oldText := regexp.MustCompile(`"?<[Pp][^,]*>free[^,]*`)
		address := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/[^,"\\ ]+`)
		// The text of old rules is saved there by today's.
		plain := func(s string) string { return oldText.ReplaceAllString(address.ReplaceAllString(s, "FILE"), "TEXT") }
		if plain(again) != plain(string(data)) {
			t.Errorf("the other site's table:\n%s\nwas\n%s", plain(again), plain(string(data)))
		}
		other.checkLog()
	})
}

// TestCSVExportDemo - whatever a site has, its content types' tables
// brought back change nothing: every type of the demo content.
func TestCSVExportDemo(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		site := serveSiteWith(t, db, true)
		s := csvSite{t, db, database.ClientFor(db.DB), t.TempDir()}
		types, err := s.client.ContentTypeDef.Query().All(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		rows := 0
		for _, ct := range types {
			name := filepath.Join(s.dir, ct.MachineName+".csv")
			_, told, err := s.export("-type", ct.MachineName, "-columns", "all", name)
			if err != nil {
				t.Errorf("%s: %v", ct.MachineName, err)
				continue
			}
			var n int
			if _, err := fmt.Sscanf(told, "Rows: %d", &n); err != nil {
				t.Fatalf("%s: %v\n%s", ct.MachineName, err, told)
			}
			rows += n
			out := s.loadType(ct.MachineName, []string{"-clear-empty", name}, "added: 0", "changed: 0", fmt.Sprintf("left as they are: %d", n))
			if strings.Contains(out, "skipped") {
				t.Errorf("%s: %s", ct.MachineName, out)
			}
		}
		if rows < 10 {
			t.Errorf("%d items on the demo site", rows)
		}
		site.checkLog()
	})
}
