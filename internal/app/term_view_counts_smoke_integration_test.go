//go:build dbintegration

package app

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestTermViewCounts - a View of terms from a theme's demo set with its
// vocabulary's field, the number of a term's items (of the counted types,
// the terms with items, the most first) and its terms linking to a list
// of content filtered by them; the admin offers the vocabulary's fields
// and saves the counted types and the list linked to (a list that can't
// be one - the terms' pages).
func TestTermViewCounts(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: Shelf\nregions:\n  - {id: sidebar, label: Sidebar}\n",
		// The example of docs/themes/templates.md (Views of terms).
		"templates/views/sections.html": `{{define "view_sections"}}
<ul class="sections">
    {{range $i, $it := .items}}{{$term := index $.terms $i}}
    <li>{{with .URL}}<a href="{{.}}">{{$term.Name}}</a>{{else}}{{$term.Name}}{{end}}
        {{with $term.Text "field_motto"}}<em>{{.}}</em>{{end}}
        {{range $f := $.fields}}{{if eq $f.MachineName "term_count"}}
        <small>{{plural (index $it.Values $f.ID) "@count item" "@count items"}}</small>
        {{else if gt $f.ID 0}}{{with index $it.Values $f.ID}}
        <span>{{template "dynamic_list_field_value_raw" (dict "Field" $f "Value" . "Item" $it)}}</span>
        {{end}}{{end}}{{end}}</li>
    {{end}}
</ul>
{{if .showPagination}}{{template "pagination.html" .}}{{end}}
{{end}}`,
		"demo/en.yaml": `site:
  theme: shelf
vocabularies:
  - name: sections
    label: Sections
    path: sections
    fields:
      - {storage: field_motto, label: Motto}
    terms:
      - name: Tools
        fields: {field_motto: Sharp and ready}
      - Wood
      - Empty
field_storages:
  - {name: field_motto, type: text}
  - {name: field_section, type: taxonomy, vocabulary: sections}
content_types:
  - name: item
    label: Item
    comments: hidden
    fields:
      - {storage: field_section, label: Section, show_on_detail: true}
  - name: note
    label: Note
    comments: hidden
    fields:
      - {storage: field_section, label: Section}
nodes:
  - {key: saw, type: item, title: A saw, fields: {field_section: Tools}}
  - {key: plane, type: item, title: A plane, fields: {field_section: Tools}}
  - {key: plank, type: item, title: A plank, fields: {field_section: Wood}}
  - {key: news, type: note, title: Wood news, fields: {field_section: Wood}}
  - {key: more, type: note, title: More wood news, fields: {field_section: Wood}}
views:
  - name: catalog
    label: Catalog
    display_type: page
    path: catalog
    fields:
      - {builtin: title, link_to: content}
    filters:
      - {builtin: content_type, operator: in, value: item}
      - {builtin: status, operator: eq, value: "1"}
      - {storage: field_section, operator: in, exposed: section, exposed_label: Section}
  - name: section_list
    label: Sections list
    base: term
    display_type: page
    path: section-list
    style: list
    count_types: [item]
    link_view: catalog
    fields:
      - {builtin: term_name, link_to: content}
      - {storage: field_motto}
      - {builtin: term_count, label: Items, show_label: true}
    filters:
      - {builtin: term_vocabulary, operator: in, value: sections}
      - {builtin: term_count, operator: not_empty}
    sorts:
      - {builtin: term_count, direction: desc}
  - name: section_cards
    label: Section cards
    base: term
    display_type: page
    path: section-cards
    theme_template: sections
    count_types: [item]
    link_view: catalog
    fields:
      - {builtin: term_name}
      - {storage: field_motto}
      - {builtin: term_count}
    filters:
      - {builtin: term_vocabulary, operator: in, value: sections}
`,
	}
	for name, text := range files {
		path := filepath.Join(dir, "shelf", name)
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
		s := serveSiteOpts(t, db, siteOptions{demoSet: "shelf"}, "en")
		guest := s.visitor()
		id := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(query), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		tools := id("SELECT id FROM taxonomy_term_data WHERE name = ?", "Tools")
		wood := id("SELECT id FROM taxonomy_term_data WHERE name = ?", "Wood")
		list := id("SELECT id FROM view_displays WHERE machine_name = ?", "section_list")
		catalog := id("SELECT id FROM view_displays WHERE machine_name = ?", "catalog")
		motto := id("SELECT id FROM field_storages WHERE machine_name = ?", "field_motto")

		// Tools (2 items) before Wood (1 item: notes aren't counted),
		// Empty left out; the names link to the catalog filtered by them.
		_, page := guest.get("/section-list")
		_, rows, _ := strings.Cut(page, `id="view-list-container"`)
		toolsAt, woodAt := strings.Index(rows, ">Tools<"), strings.Index(rows, ">Wood<")
		if toolsAt < 0 || woodAt < toolsAt || strings.Contains(rows, ">Empty<") {
			t.Errorf("the terms with items, the most first:\n%s", rows)
		}
		for _, want := range []string{fmt.Sprintf(`href="/catalog?section=%d"`, tools), fmt.Sprintf(`href="/catalog?section=%d"`, wood), "Sharp and ready"} {
			if !strings.Contains(rows, want) {
				t.Errorf("no %s:\n%s", want, rows)
			}
		}
		// A theme's template: the terms' values, the numbers, the links.
		_, cards := guest.get("/section-cards")
		for _, want := range []string{fmt.Sprintf(`<a href="/catalog?section=%d">Tools</a>`, tools), "<em>Sharp and ready</em>", `<span class="item-field-value">Sharp and ready</span>`,
			"<small>2 items</small>", "<small>1 item</small>", "<small>0 items</small>"} {
			if !strings.Contains(cards, want) {
				t.Errorf("the theme's template: no %s:\n%s", want, cards)
			}
		}
		if _, filtered := guest.get(fmt.Sprintf("/catalog?section=%d", tools)); !strings.Contains(filtered, "A saw") || strings.Contains(filtered, "A plank") {
			t.Error("the catalog isn't filtered by the term linked from")
		}

		// The admin: the vocabulary's field to show, the settings.
		s.signIn()
		edit := fmt.Sprintf("/admin/config/views/%d", list)
		_, admin := s.get(edit)
		if !strings.Contains(admin, fmt.Sprintf(`<option value="field:%d"`, motto)) {
			t.Error("the vocabulary's field isn't offered")
		}
		if !strings.Contains(admin, `id="settings-count-type-item" value="item" checked`) || strings.Contains(admin, `id="settings-count-type-note" value="note" checked`) {
			t.Error("the counted types aren't ticked")
		}
		if !strings.Contains(admin, fmt.Sprintf(`<option value="%d" selected>Catalog (/catalog)</option>`, catalog)) {
			t.Error("the list linked to isn't chosen")
		}
		save := func(link int, types ...string) {
			t.Helper()
			form := url.Values{"csrf_token": {s.csrf(edit)}, "label": {"Sections list"}, "display_type": {"page"}, "url_path": {"section-list"},
				"display_style": {"list"}, "page_size": {"10"}, "status": {"1"}, "term_link_display_id": {strconv.Itoa(link)}, "count_content_types": types}
			if resp := s.post(edit, form); resp.StatusCode >= http.StatusBadRequest || strings.Contains(resp.Header.Get("Location"), "error") {
				t.Fatalf("saving the settings: %d → %q", resp.StatusCode, resp.Header.Get("Location"))
			}
		}
		saved := func() (string, int) {
			t.Helper()
			var types string
			var link *int
			if err := db.DB.QueryRow(db.Dialect.Rebind("SELECT count_content_types, term_link_display_id FROM view_displays WHERE id = ?"), list).Scan(&types, &link); err != nil {
				t.Fatal(err)
			}
			if link == nil {
				return types, 0
			}
			return types, *link
		}
		save(catalog, "note", "item", "nothing")
		if types, link := saved(); types != "note,item" || link != catalog {
			t.Errorf("saved: %q %d", types, link)
		}
		// Not a list of content: the terms' pages.
		save(list)
		if types, link := saved(); types != "" || link != 0 {
			t.Errorf("saved: %q %d", types, link)
		}
		if _, admin := s.get(edit); !strings.Contains(admin, "every content type") || !strings.Contains(admin, "their pages") {
			t.Error("the summary of the settings")
		}
		s.checkLog()
	})
}
