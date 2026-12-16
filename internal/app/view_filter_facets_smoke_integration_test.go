//go:build dbintegration

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestViewFilterFacets - a View page's filters counting their options,
// showing the terms' pictures and a price's range, from a theme's demo
// set: the counts follow the other filters (their own value left out),
// an option finding none is pale, the range leaves out both ends of the
// price; a type closed to guests counts for its members alone. The
// filters alone (?_filters=1) have them too, with the number of items
// their values find; the admin tells of them and saves them.
func TestViewFilterFacets(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: Workshop\nregions:\n  - {id: sidebar, label: Sidebar}\n",
		"demo/en.yaml": `site:
  theme: workshop
image_styles:
  - {name: swatch, label: Swatch, width: 64, height: 64, mode: fill, anchor: center}
vocabularies:
  - name: woods
    label: Woods
    path: woods
    fields:
      - {storage: field_swatch, label: Swatch}
    terms:
      - name: Oak
        fields: {field_swatch: {picture: 1}}
      - Ash
      - Elm
field_storages:
  - {name: field_swatch, type: image}
  - {name: field_wood, type: taxonomy, vocabulary: woods}
  - {name: field_price, type: number}
content_types:
  - name: chair
    label: Chair
    comments: hidden
    fields:
      - {storage: field_wood, label: Wood}
      - {storage: field_price, label: Price}
  - name: prototype
    label: Prototype
    comments: hidden
    fields:
      - {storage: field_wood, label: Wood}
      - {storage: field_price, label: Price}
nodes:
  - {key: a, type: chair, title: Oak chair, fields: {field_wood: Oak, field_price: 120}}
  - {key: b, type: chair, title: Oak stool, fields: {field_wood: Oak, field_price: 80}}
  - {key: c, type: chair, title: Elm chair, fields: {field_wood: Elm, field_price: 300}}
  - {key: d, type: prototype, title: Ash prototype, fields: {field_wood: Ash, field_price: 9000}}
views:
  - name: catalogue
    label: Catalogue
    display_type: page
    path: catalogue
    fields:
      - {builtin: title}
    filters:
      - {builtin: status, operator: eq, value: "1"}
      - {storage: field_wood, operator: in, exposed: wood, exposed_label: Wood, option_counts: true, option_image: field_swatch, option_image_style: swatch}
      - {storage: field_price, operator: gte, exposed: from, exposed_label: Price from, show_range: true}
      - {storage: field_price, operator: lte, exposed: to, exposed_label: Price to}
`,
	}
	for name, text := range files {
		path := filepath.Join(dir, "workshop", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths.SetThemesDir(dir)
	t.Cleanup(func() { paths.SetThemesDir("") })

	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSiteOpts(t, db, siteOptions{demoSet: "workshop"}, "en")
		id := func(q string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(q), args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		wood := map[string]string{}
		for _, name := range []string{"Oak", "Ash", "Elm"} {
			wood[name] = fmt.Sprint(id(`SELECT id FROM taxonomy_term_data WHERE name = ?`, name))
		}
		s.signIn()
		if _, ok := s.submit(fmt.Sprintf("/admin/config/content-types/%d", id(`SELECT id FROM content_types WHERE machine_name = ?`, "prototype")), "",
			url.Values{"view_roles": {entity.RoleUser}}); !ok {
			t.Fatal("close the prototypes")
		}
		guest := s.visitor()

		// option - the wood's option of the term, as the form shows it.
		option := func(page, term string) string {
			t.Helper()
			m := regexp.MustCompile(`(?s)<div class="form-check form-check-inline( is-empty)?">\s*<input[^>]*name="wood"[^>]*value="` + wood[term] + `"[^>]*>\s*<label[^>]*>(.*?)</label>`).FindStringSubmatch(page)
			if m == nil {
				t.Fatalf("no %s to choose:\n%s", term, page)
			}
			label := regexp.MustCompile(`<img [^>]*src="([^"]+)"[^>]*class="view-filter-image">`).ReplaceAllString(m[2], "[$1]")
			label = regexp.MustCompile(`\[[^\]]*/swatch/[^\]]*\]`).ReplaceAllString(label, "[swatch]")
			return strings.Join(strings.Fields(m[1]+" "+label), " ")
		}
		rangeOf := func(page string) string {
			t.Helper()
			m := regexp.MustCompile(`<span class="form-text view-filter-range">([^<]*)</span>`).FindAllStringSubmatch(page, -1)
			if len(m) != 1 {
				t.Fatalf("%d ranges:\n%s", len(m), page)
			}
			return m[0][1]
		}
		for _, c := range []struct {
			who              string
			as               *site
			query            string
			oak, ash, elm, r string
		}{
			{"a guest", guest, "", `[swatch]Oak <span class="view-filter-count">2</span>`, `is-empty Ash <span class="view-filter-count">0</span>`, `Elm <span class="view-filter-count">1</span>`, "80 - 300"},
			{"a member", s, "", `[swatch]Oak <span class="view-filter-count">2</span>`, `Ash <span class="view-filter-count">1</span>`, `Elm <span class="view-filter-count">1</span>`, "80 - 9,000"},
			{"a wood chosen: its own count left as it is", guest, "?wood=" + wood["Elm"], `[swatch]Oak <span class="view-filter-count">2</span>`, `is-empty Ash <span class="view-filter-count">0</span>`, `Elm <span class="view-filter-count">1</span>`, "300 - 300"},
			{"a price: the range without it", guest, "?from=100&to=1000", `[swatch]Oak <span class="view-filter-count">1</span>`, `is-empty Ash <span class="view-filter-count">0</span>`, `Elm <span class="view-filter-count">1</span>`, "80 - 300"},
		} {
			code, page := c.as.get("/catalogue" + c.query)
			if code != http.StatusOK {
				t.Fatalf("%s: %d", c.who, code)
			}
			for term, want := range map[string]string{"Oak": c.oak, "Ash": c.ash, "Elm": c.elm} {
				if got := option(page, term); got != want {
					t.Errorf("%s: %s is %q, want %q", c.who, term, got, want)
				}
			}
			if got := rangeOf(page); got != c.r {
				t.Errorf("%s: the range %q, want %q", c.who, got, c.r)
			}
			for _, want := range []string{`data-found-filters="/catalogue"`, `data-follows="wood"`, `data-follows="from"`} {
				if !strings.Contains(page, want) {
					t.Errorf("%s: no %s", c.who, want)
				}
			}
			if strings.Contains(page, `data-follows="to"`) || strings.Contains(page, "data-found-only") {
				t.Errorf("%s: a filter follows that shouldn't", c.who)
			}
		}

		// The filters alone.
		resp, err := guest.client.Get(guest.base + "/catalogue?from=100&_filters=1")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var form struct {
			HTML  string
			Total *int
		}
		if err := json.NewDecoder(resp.Body).Decode(&form); err != nil {
			t.Fatal(err)
		}
		if option(form.HTML, "Oak") != `[swatch]Oak <span class="view-filter-count">1</span>` || rangeOf(form.HTML) != "80 - 300" {
			t.Errorf("the filters alone: %s", form.HTML)
		}
		// The oak chair and the elm one (the prototype is closed to guests).
		if form.Total == nil || *form.Total != 2 {
			t.Errorf("the filters alone find %v items, want 2", form.Total)
		}

		// The admin: the filters tell of their settings; the wood's
		// pictures are offered from its vocabulary; a range saved.
		display := id(`SELECT id FROM view_displays WHERE machine_name = ?`, "catalogue")
		edit := fmt.Sprintf("/admin/config/views/%d", display)
		_, admin := s.get(edit)
		for _, want := range []string{"with the number of items, with pictures", "with the range found", `data-option-image-style="swatch"`,
			fmt.Sprintf(`data-term-images="[{&#34;id&#34;:%d,&#34;label&#34;:&#34;Swatch&#34;}]"`, id(`SELECT id FROM field_storages WHERE machine_name = ?`, "field_swatch"))} {
			if !strings.Contains(admin, want) {
				t.Errorf("the display's page has no %s", want)
			}
		}
		to := id(`SELECT id FROM view_filters WHERE view_display_id = ? AND exposed_param = ?`, display, "to")
		price := id(`SELECT id FROM field_storages WHERE machine_name = ?`, "field_price")
		resp = s.post(fmt.Sprintf("%s/filters/%d", edit, to), url.Values{"csrf_token": {s.csrf(edit)}, "target": {fmt.Sprintf("field:%d", price)}, "operator": {"lte"},
			"exposed": {"1"}, "exposed_param": {"to"}, "exposed_label": {"Price to"}, "show_range": {"1"}, "option_counts": {"1"}})
		if resp.StatusCode >= http.StatusBadRequest || strings.Contains(resp.Header.Get("Location"), "error") {
			t.Fatalf("save the filter: %d %s", resp.StatusCode, resp.Header.Get("Location"))
		}
		if n := id(`SELECT COUNT(*) FROM view_filters WHERE id = ? AND show_range = ? AND option_counts = ?`, to, true, false); n != 1 {
			t.Error("the price's range isn't saved, or a count is kept by a number")
		}
		s.checkLog()
	})
}
