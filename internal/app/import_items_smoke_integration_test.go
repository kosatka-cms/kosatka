//go:build dbintegration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// testEventType adds a vocabulary "Cities" with a term "Riga" and the type
// "event" with a field of every kind an import fills (and components, which it
// doesn't), with a history.
func testEventType(t *testing.T, client *generated.Client) {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	vocabulary, err := client.TaxonomyVocabulary.Create().SetName("Cities").SetSlug("cities").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.TaxonomyTermData.Create().SetVid(vocabulary.ID).SetName("Riga").SetSlug("cities/riga").SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	types := database.NewContentTypeRepository(client)
	ct, err := types.CreateContentType(ctx, entity.ContentTypeDef{MachineName: "event", Label: "Event", PathPattern: "events/[node:title]", Status: 1, CreatedBy: 1, Revisions: true, RevisionsKeep: 10})
	if err != nil {
		t.Fatal(err)
	}
	// The JSON a field's settings are kept as.
	config := func(s string) map[string]any {
		if s == "" {
			return nil
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for i, f := range []struct {
		name, label    string
		typ            entity.ContentTypeFieldType
		config, widget string
		required       bool
	}{
		{"field_about", "About", entity.FieldTypeText, "", `{"widget": "safe_html"}`, false},
		{"field_code", "Code", entity.FieldTypeText, `{"max_len": 20}`, "", false},
		{"field_price", "Price", entity.FieldTypeNumber, `{"min": 0, "suffix": " EUR", "decimals": 2, "number_kind": "decimal"}`, "", false},
		{"field_date", "Date", entity.FieldTypeDate, `{"date_time": "optional", "date_end": "optional"}`, "", true},
		{"field_day", "Day", entity.FieldTypeDate, "", "", false},
		{"field_free", "Free", entity.FieldTypeBool, "", "", false},
		{"field_age", "Age", entity.FieldTypeList, `{"allowed_values": [{"value": "0", "label": "Any"}, {"value": "18", "label": "Adults"}]}`, "", false},
		{"field_city", "City", entity.FieldTypeTaxonomy, fmt.Sprintf(`{"vocabulary_id": %d}`, vocabulary.ID), "", false},
		{"field_cities", "Tour", entity.FieldTypeTaxonomy, fmt.Sprintf(`{"vocabulary_id": %d, "multiple": true}`, vocabulary.ID), "", false},
		{"field_related", "Related", entity.FieldTypeReference, `{"target_content_type": "event", "multiple": true}`, "", false},
		{"field_host", "Host", entity.FieldTypeUser, "", "", false},
		{"field_site", "Site", entity.FieldTypeLink, `{"link_title": "optional"}`, "", false},
		{"field_place", "Place", entity.FieldTypeLocation, "", "", false},
		{"field_stops", "Stops", entity.FieldTypeLocation, `{"multiple": true}`, "", false},
		{"field_email", "Email", entity.FieldTypeEmail, "", "", false},
		{"field_phone", "Phone", entity.FieldTypePhone, "", "", false},
		{"field_photo", "Photo", entity.FieldTypeImage, `{"multiple": true}`, "", false},
		{"field_doc", "Programme", entity.FieldTypeFile, "", `{"allowed_extensions": ["txt", "pdf"]}`, false},
		{"field_components", "Components", entity.FieldTypeComponents, "", "", false},
	} {
		if _, err := types.CreateField(ctx, entity.FieldInstanceDef{
			ContentTypeID: ct.ID, MachineName: f.name, Label: f.label, FieldType: f.typ, Config: config(f.config), WidgetConfig: config(f.widget),
			Required: f.required, ShowOnDetail: true, ShowLabel: true, UsableInDetail: true, UsableInForm: true, SortOrder: i,
		}); err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
	}
}

// testItemSite - the files an item's addresses name: a picture, a text, a
// picture that moved; hits counts the downloads.
func testItemSite(t *testing.T) (base string, hits *[]string) {
	picture := testPicture(t)
	hits = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.Path)
		switch r.URL.Path {
		case "/a.png", "/b.png", "/show.php":
			_, _ = w.Write(picture)
		case "/programme.txt":
			_, _ = io.WriteString(w, "19:00 doors")
		case "/moved.png":
			http.Redirect(w, r, "/a.png", http.StatusMovedPermanently)
		case "/home.png":
			// A site that sends to its front page for what it doesn't have.
			http.Redirect(w, r, "/", http.StatusFound)
		case "/":
			_, _ = io.WriteString(w, "<!DOCTYPE html><html><body>Welcome</body></html>")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, hits
}

// TestSaveItem - the items an import saves whole: every kind of field from
// text; a dry run tells the same and changes nothing; the same values
// again - not written; only the given fields change, the rest (components too)
// stay; the history keeps it; what's wrong refuses the item, all of it
// told; a deleted item isn't brought back; a file that can't be downloaded is
// tried once a run, one that moved is followed; a term is named with its
// parents, and made under them.
func TestSaveItem(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		ctx, client := context.Background(), database.ClientFor(db.DB)
		testEventType(t, client)
		site, hits := testItemSite(t)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(query), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		logger := slog.New(slog.DiscardHandler)
		outbound.SetAllowPrivate(true)
		t.Cleanup(func() { outbound.SetAllowPrivate(false) })
		uploads := files.NewFileUploadService(paths.PublicStore(), database.NewUploadSettingsRepository(db.DB), database.NewAccountSettingsRepository(db.DB), database.NewTextFormatRepository(client), logger)
		// run - a run of the import, dry or not.
		run := func(t *testing.T, dry bool, do func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType)) {
			t.Helper()
			imp, err := importer.New(ctx, importer.Config{Client: client, Source: "table", DryRun: dry, Out: io.Discard, HTTP: outbound.Downloads(importer.DownloadTimeout), Uploads: uploads, Logger: logger})
			if err != nil {
				t.Fatal(err)
			}
			err = imp.Run(ctx, func(ctx context.Context, _ importkit.Import, _ []string) error {
				if err := imp.Origin(ctx, "event"); err != nil {
					return err
				}
				ct, err := imp.ContentType(ctx, "event")
				if err != nil {
					return err
				}
				do(ctx, imp, ct)
				return nil
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		options := importkit.ItemOptions{NewTerms: true, Separator: ","}
		save := func(t *testing.T, ctx context.Context, imp *importer.Import, it importkit.Item) importkit.ItemResult {
			t.Helper()
			res, err := imp.SaveItem(ctx, it)
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		// told - the problems or warnings as "target: text".
		told := func(list []importkit.ItemProblem) string {
			var out []string
			for _, p := range list {
				out = append(out, p.Target+" ("+p.Label+"): "+p.Text)
			}
			return strings.Join(out, "\n")
		}
		// changes - the changes as "label: old > new".
		changes := func(res importkit.ItemResult) string {
			var out []string
			for _, c := range res.Changes {
				out = append(out, c.Label+": "+c.Old+" > "+c.New)
			}
			return strings.Join(out, "\n")
		}
		one := func(values map[string]string) map[string][]string {
			out := map[string][]string{}
			for k, v := range values {
				out[k] = []string{v}
			}
			return out
		}

		winter := one(map[string]string{
			"title": "Winter  fair", "old_path": "https://old.example.com/winter.html", "author": "admin@example.com", "created": "05.12.2026 10:30",
			"published": "yes", "sticky": "1", "seo_title": "The winter fair", "seo_description": "Stalls and\nmusic",
			"field_about": "Stalls.\n\nMusic & tea <3", "field_code": "W-1", "field_price": "1 200,50", "field_date": "17.01.2027", "field_date:time": "19:00", "field_date:end_time": "1:30",
			"field_day": "2027-01-18", "field_free": "no", "field_age": "adults", "field_city": "riga", "field_cities": "Riga, Tartu, Tartu",
			"field_host": "Admin", "field_site": "example.com/fair", "field_site:title": "The fair",
			"field_place:lat": "56,9496", "field_place:lng": "24.1052", "field_place:address": "Dome square, 1", "field_stops": "56.95, 24.11", "field_email": "fair@example.com", "field_phone": "+371 20000000",
			"field_photo": site + "/a.png, " + site + "/lost.png, " + site + "/show.php?id=5", "field_photo:alt": "Stalls, , Music", "field_doc": site + "/programme.txt",
		})

		t.Run("targets", func(t *testing.T) {
			run(t, true, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				targets, err := imp.Targets(ctx, ct)
				if err != nil {
					t.Fatal(err)
				}
				byName := map[string]importkit.Target{}
				for _, target := range targets {
					byName[target.Name] = target
				}
				for name := range winter {
					if byName[name].Label == "" {
						t.Errorf("no target %s", name)
					}
				}
				if _, ok := byName["field_components"]; ok {
					t.Error("components as a target")
				}
				if d := byName["field_date"]; !d.Required || d.Kind != importkit.KindDate || d.Finds {
					t.Errorf("the date's target: %+v", d)
				}
				if a := byName["field_age"]; !slices.Equal(a.Choices, []string{"Any", "Adults"}) {
					t.Errorf("the list's choices: %v", a.Choices)
				}
				if !byName["field_code"].Finds || byName["field_about"].Finds || !byName["field_cities"].Multiple {
					t.Error("what finds an item, what takes several")
				}
			})
		})

		t.Run("a dry run", func(t *testing.T) {
			nodes, terms, records := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM taxonomy_term_data`), count(`SELECT COUNT(*) FROM import_items`)
			run(t, true, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				res := save(t, ctx, imp, importkit.Item{Type: ct, Kind: "row", Key: "w", Values: winter, ItemOptions: options})
				if res.State != importkit.ItemNew || res.ID != 0 || len(res.Problems) > 0 || !slices.Equal(res.NewTerms, []string{"Tartu"}) {
					t.Errorf("a new item: %+v", res)
				}
				// Three pictures and a document to download; what tells the
				// item at a glance, not its texts.
				if about := strings.Join(res.About, " | "); res.Files != 4 || about != "W-1 | 1200.50 EUR | 2027-01-17 19:00 | 2027-01-18 | Adults" {
					t.Errorf("a new item's files to download: %d, about it: %s", res.Files, about)
				}
				// A later row names it, and the new term once more.
				res = save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": "Spring fair", "field_date": "1.4.2027", "field_related": "winter fair", "field_city": "Tartu"}), ItemOptions: options})
				if res.State != importkit.ItemNew || len(res.Problems) > 0 || len(res.NewTerms) > 0 {
					t.Errorf("an item naming an earlier row's: %+v", res)
				}
			})
			if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM taxonomy_term_data`) != terms || count(`SELECT COUNT(*) FROM import_items`) != records || len(*hits) > 0 {
				t.Errorf("the dry run changed the site or downloaded: %v", *hits)
			}
		})

		var id int
		t.Run("a new item", func(t *testing.T) {
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				res := save(t, ctx, imp, importkit.Item{Type: ct, Kind: "row", Key: "w", Values: winter, ItemOptions: options})
				if res.State != importkit.ItemNew || res.ID == 0 || res.Path != "events/winter-fair" || res.Title != "Winter fair" || !slices.Equal(res.NewTerms, []string{"Tartu"}) {
					t.Fatalf("%+v", res)
				}
				if res.Files != 3 {
					t.Errorf("the files downloaded: %d, want 3", res.Files)
				}
				if got := told(res.Warnings); !strings.Contains(got, "field_photo (Photo): "+site+"/lost.png: not downloaded (HTTP 404)") || len(res.Warnings) != 1 {
					t.Errorf("the warnings: %s", got)
				}
				id = res.ID
				if got, ok := imp.Imported("row", "w"); !ok || got != id {
					t.Errorf("its record: %d, %v", got, ok)
				}
			})
			code, page := s.get("/events/winter-fair")
			if code != 200 {
				t.Fatalf("its page: %d", code)
			}
			for _, want := range []string{"<p>Stalls.</p><p>Music &amp; tea &lt;3</p>", "<title>The winter fair", "Stalls and music", "1,200.50 EUR", "19:00", "Adults", "Tartu", "https://example.com/fair", "The fair", "Dome square, 1", "56.95, 24.11", "371 20000000</a>"} {
				if !strings.Contains(page, want) {
					t.Errorf("its page has no %q", want)
				}
			}
			if n := count(`SELECT COUNT(*) FROM nodes WHERE id = ? AND status = 1 AND sticky = ?`, id, true); n != 1 {
				t.Error("published, at the top of lists")
			}
			if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = 'winter.html' AND to_path = '/events/winter-fair'`); n != 1 {
				t.Error("no redirect from its old address")
			}
			if n := count(`SELECT COUNT(*) FROM taxonomy_index WHERE nid = ?`, id); n != 2 {
				t.Errorf("its terms in the index: %d, want 2", n)
			}
			if n := count(`SELECT COUNT(*) FROM node_revisions WHERE node_id = ?`, id); n != 1 {
				t.Errorf("its versions: %d, want 1", n)
			}
			var alts []string
			rows, err := db.DB.Query(db.Dialect.Rebind(`SELECT f.alt FROM field_value_file_multi v JOIN files f ON f.id = v.file_id WHERE v.record_id = ? ORDER BY v.delta`), id)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var alt string
				if err := rows.Scan(&alt); err != nil {
					t.Fatal(err)
				}
				alts = append(alts, alt)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(alts, []string{"Stalls", "Music"}) {
				t.Errorf("the pictures' texts: %q, want each its own", alts)
			}
		})

		t.Run("the same again", func(t *testing.T) {
			versions, downloaded := count(`SELECT COUNT(*) FROM node_revisions`), len(*hits)
			values := one(map[string]string{})
			for k, v := range winter {
				values[k] = v
			}
			// The lost picture aside: it would be tried again.
			values["field_photo"], values["field_photo:alt"] = []string{site + "/a.png, " + site + "/show.php?id=5"}, []string{"Stalls, Music"}
			for _, dry := range []bool{true, false} {
				run(t, dry, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
					res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Kind: "row", Key: "w", Values: values, ItemOptions: options})
					if res.State != importkit.ItemSame {
						t.Errorf("dry %v: %s, %s", dry, res.State, changes(res))
					}
				})
			}
			if count(`SELECT COUNT(*) FROM node_revisions`) != versions || len(*hits) != downloaded {
				t.Error("written or downloaded again")
			}
		})

		t.Run("a change", func(t *testing.T) {
			values := one(map[string]string{"title": "Winter fair", "field_price": "15", "field_cities": "Tartu, Riga, Cesis", "field_date:time": "18:00", "field_about": "", "path": "/fairs/winter", "field_age": "", "field_photo:alt": "Stalls, The band"})
			want := "Address: events/winter-fair > fairs/winter\nPrice: 1200.5 > 15\nDate: 2027-01-17 19:00 - 2027-01-18 01:30 > 2027-01-17 18:00 - 2027-01-18 01:30\nTour: Riga, Tartu > Riga, Tartu, Cesis\nPhoto: alternative text: Music > The band"
			for _, dry := range []bool{true, false} {
				run(t, dry, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
					res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Kind: "row", Key: "w", Values: values, ItemOptions: options})
					if res.State != importkit.ItemChanged || changes(res) != want {
						t.Errorf("dry %v: %s\n%s\nwant\n%s", dry, res.State, changes(res), want)
					}
				})
			}
			if code, page := s.get("/fairs/winter"); code != 200 || !strings.Contains(page, "15.00 EUR") || !strings.Contains(page, "Stalls.") || !strings.Contains(page, "Adults") {
				t.Errorf("the changed page: %d", code)
			}
			if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = 'events/winter-fair' AND to_path = '/fairs/winter'`); n != 1 {
				t.Error("the old address doesn't lead to the new one")
			}
			if n := count(`SELECT COUNT(*) FROM node_revisions WHERE node_id = ?`, id); n != 2 {
				t.Errorf("its versions: %d, want 2", n)
			}
			// A location: its address alone, several of them (a comma splits
			// them, one before it doesn't), its point and the address goes
			// with the old one; the same point written another way isn't a
			// change.
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				for _, c := range []struct {
					values map[string]string
					want   string
				}{
					{map[string]string{"field_place:address": "The square"}, "Place: Dome square, 1 - 56.9496, 24.1052 > The square - 56.9496, 24.1052"},
					{map[string]string{"field_place": "N56.9496 E24.1052"}, ""},
					{map[string]string{"field_stops": `56.95\, 24.11, 57\, 24`, "field_stops:address": "First, Second"}, "Stops: 56.95, 24.11 > First - 56.95, 24.11, Second - 57, 24"},
					{map[string]string{"field_place": "57, 25"}, "Place: The square - 56.9496, 24.1052 > 57, 25"},
				} {
					res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Values: one(c.values), ItemOptions: options})
					if got := changes(res); got != c.want || (c.want == "") != (res.State == importkit.ItemSame) {
						t.Errorf("%v: %s\n%s\nwant\n%s", c.values, res.State, got, c.want)
					}
				}
				res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Values: one(map[string]string{"field_place:lat": "north", "field_stops": "Riga"}), ItemOptions: options})
				if got := told(res.Problems); res.State != importkit.ItemRefused || !strings.Contains(got, `field_place (Place): "north, 25" is not a latitude`) || !strings.Contains(got, `field_stops (Stops): "Riga" is not a latitude`) {
					t.Errorf("not coordinates: %s\n%s", res.State, got)
				}
			})
			// An empty value empties when asked to.
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				emptying := options
				emptying.ClearEmpty = true
				res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Values: one(map[string]string{"field_age": "", "field_cities": "", "field_photo": "", "field_date:end": "", "field_site": "", "field_stops": "", "field_place:lat": "", "field_place:lng": ""}), ItemOptions: emptying})
				if got := changes(res); res.State != importkit.ItemChanged || !strings.Contains(got, "Age: Adults > ") || !strings.Contains(got, "Tour: Tartu, Riga, Cesis > ") || !strings.Contains(got, "Date: 2027-01-17 18:00 - 2027-01-18 01:30 > 2027-01-17 18:00") ||
					!strings.Contains(got, "Place: 57, 25 > \n") && !strings.HasSuffix(got, "Place: 57, 25 > ") || !strings.Contains(got, "Second - 57, 24 > ") {
					t.Errorf("%s: %q", res.State, got)
				}
				res = save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Values: one(map[string]string{"field_date": "", "title": ""}), ItemOptions: emptying})
				if got := told(res.Problems); res.State != importkit.ItemRefused || !strings.Contains(got, "title (Title)") || !strings.Contains(got, "field_date (Date)") {
					t.Errorf("a required field emptied: %s\n%s", res.State, got)
				}
			})
			if n := count(`SELECT COUNT(*) FROM taxonomy_index WHERE nid = ?`, id); n != 1 {
				t.Errorf("its terms in the index: %d, want 1", n)
			}
		})

		t.Run("refused", func(t *testing.T) {
			nodes, terms := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM taxonomy_term_data`)
			for _, dry := range []bool{true, false} {
				run(t, dry, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
					res := save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{
						"title": "Broken", "path": "fairs/winter", "author": "nobody", "created": "yesterday", "published": "perhaps",
						"field_code": strings.Repeat("x", 21), "field_price": "from 500", "field_date": "17.13.2027", "field_free": "?", "field_age": "Kids",
						"field_city": "Liepaja", "field_related": "Nothing", "field_host": "nobody", "field_email": "fair at example", "field_photo": "a.png",
					}), ItemOptions: options})
					got := told(res.Problems)
					for _, want := range []string{"path (Address)", "author (Author)", "created (Creation date)", "published (Published)", "field_code (Code)", "field_price (Price)", "field_date (Date)", "field_free (Free)", "field_age (Age)", "Any, Adults", "field_related (Related)", "field_host (Host)", "field_email (Email)", "field_photo (Photo)"} {
						if !strings.Contains(got, want) {
							t.Errorf("no problem %q", want)
						}
					}
					if res.State != importkit.ItemRefused || len(res.Problems) != 13 {
						t.Errorf("%s, %d problems:\n%s", res.State, len(res.Problems), got)
					}
					// A new item has to have the required field; no new terms.
					strict := options
					strict.NewTerms = false
					res = save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": "No date", "field_city": "Liepaja"}), ItemOptions: strict})
					if got := told(res.Problems); res.State != importkit.ItemRefused || !strings.Contains(got, "field_date (Date): a value is needed") || !strings.Contains(got, `field_city (City): there is no term "Liepaja"`) {
						t.Errorf("%s:\n%s", res.State, got)
					}
					res = save(t, ctx, imp, importkit.Item{Type: ct, Values: map[string][]string{"title": {"Two", "Three"}, "field_date": {"2027-01-17"}, "field_code": {"1", "2"}, "field_cities": {"Riga", "Riga"}}})
					if got := told(res.Problems); got != "field_code (Code): it takes one value\ntitle (Title): it takes one value" {
						t.Errorf("several values for one:\n%s", got)
					}
					if _, err := imp.SaveItem(ctx, importkit.Item{Type: ct, Values: map[string][]string{"field_components": {"x"}}}); err == nil {
						t.Error("components from a text")
					}
				})
			}
			if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM taxonomy_term_data`) != terms {
				t.Error("a refused item left something")
			}
		})

		t.Run("found and gone", func(t *testing.T) {
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				for target, value := range map[string]string{"title": "winter fair", "path": "https://example.com/fairs/winter/", "field_code": "w-1", "field_price": "15 EUR", "field_email": "FAIR@example.com"} {
					if ids, err := imp.FindItems(ctx, ct, target, value); err != nil || !slices.Equal(ids, []int{id}) {
						t.Errorf("by %s: %v, %v", target, ids, err)
					}
				}
				second := save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": "Winter fair", "field_date": "2028-01-17", "field_related": fmt.Sprintf("fairs/winter, #%d", id)}), ItemOptions: options})
				if second.State != importkit.ItemNew || second.Path != "events/winter-fair-1" {
					t.Errorf("another of the title (the address with a redirect isn't free): %+v", second)
				}
				if ids, err := imp.FindItems(ctx, ct, "title", "Winter fair"); err != nil || len(ids) != 2 {
					t.Errorf("both by title: %v, %v", ids, err)
				}
				res := save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": "Third", "field_date": "2028-01-17", "field_related": "Winter fair"}), ItemOptions: options})
				if got := told(res.Problems); !strings.Contains(got, "several items are titled") {
					t.Errorf("an ambiguous title: %s", got)
				}
			})
			if n := count(`SELECT COUNT(*) FROM field_value_bool v JOIN nodes n ON n.id = v.record_id WHERE n.title = 'Winter fair' AND v.value = ?`, false); n != 2 {
				t.Errorf("an unset checkbox is a no: %d, want 2", n)
			}
			if n := count(`SELECT COUNT(*) FROM nodes WHERE title = 'Winter fair' AND status = 0`); n != 1 {
				t.Error("a new item isn't published unless asked")
			}
			if _, err := db.DB.Exec(db.Dialect.Rebind(`DELETE FROM nodes WHERE id = ?`), id); err != nil {
				t.Fatal(err)
			}
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				if res := save(t, ctx, imp, importkit.Item{Type: ct, ID: id, Kind: "row", Key: "w", Values: winter, ItemOptions: options}); res.State != importkit.ItemGone {
					t.Errorf("a deleted item: %s", res.State)
				}
			})
		})

		t.Run("a lost file", func(t *testing.T) {
			before := len(*hits)
			for range 2 {
				run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
					for _, title := range []string{"One", "Two", "Three"} {
						res := save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": title, "field_date": "2028-01-17", "field_photo": site + "/gone.png"}), ItemOptions: options})
						if got := told(res.Warnings); !strings.Contains(got, "/gone.png: not downloaded (HTTP 404)") {
							t.Errorf("%s: the warnings: %q", title, got)
						}
					}
				})
			}
			if n := len(*hits) - before; n != 2 {
				t.Errorf("asked for %d times, want once a run", n)
			}
		})

		t.Run("a file that moved", func(t *testing.T) {
			files := count(`SELECT COUNT(*) FROM files`)
			run(t, false, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
				res := save(t, ctx, imp, importkit.Item{Type: ct, Values: one(map[string]string{"title": "Moved", "field_date": "2028-01-17", "field_photo": site + "/moved.png, " + site + "/home.png"}), ItemOptions: options})
				if got := told(res.Warnings); res.Files != 1 || !strings.HasSuffix(got, "/home.png: not downloaded (a web page there, not the file)") || len(res.Warnings) != 1 {
					t.Errorf("%d files, the warnings: %s", res.Files, got)
				}
			})
			if n := count(`SELECT COUNT(*) FROM files`) - files; n != 1 {
				t.Errorf("the files added: %d, want the moved picture only", n)
			}
		})

		t.Run("a term under its parents", func(t *testing.T) {
			tours := func(ct *importkit.ContentType, value string) importkit.Item {
				return importkit.Item{Type: ct, Values: one(map[string]string{"title": "Tour", "field_date": "2028-01-17", "field_cities": value, "field_city": "Latvia > Centre"}), ItemOptions: options}
			}
			under := func(name, parent string) int {
				return count(`SELECT COUNT(*) FROM taxonomy_term_data t JOIN taxonomy_term_data p ON p.id = t.parent_id WHERE t.name = ? AND p.name = ?`, name, parent)
			}
			for _, dry := range []bool{true, false} {
				run(t, dry, func(ctx context.Context, imp *importer.Import, ct *importkit.ContentType) {
					// Both fields name the new "Latvia"; "Riga" is there.
					res := save(t, ctx, imp, tours(ct, "Latvia > Centre, Latvia > North > Valka, Riga > Centre"))
					if want := []string{"Latvia", "Latvia > Centre", "Latvia > North", "North > Valka", "Riga > Centre"}; len(res.Problems) > 0 || !slices.Equal(res.NewTerms, want) {
						t.Errorf("dry %v: %s, the new terms %q", dry, told(res.Problems), res.NewTerms)
					}
					if dry {
						return
					}
					if got := told(save(t, ctx, imp, tours(ct, "Centre")).Problems); got != `field_cities (Tour): several terms are named "Centre": write which one (Latvia > Centre, Riga > Centre)` {
						t.Errorf("two of the name: %s", got)
					}
				})
			}
			if under("Centre", "Latvia") != 1 || under("Centre", "Riga") != 1 || under("North", "Latvia") != 1 || under("Valka", "North") != 1 || count(`SELECT COUNT(*) FROM taxonomy_term_data WHERE name = 'Latvia'`) != 1 {
				t.Error("the terms aren't under their parents, or made twice")
			}
		})
		s.checkLog()
	})
}
