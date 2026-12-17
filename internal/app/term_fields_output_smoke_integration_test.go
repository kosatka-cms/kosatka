//go:build dbintegration

package app

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestTermFieldsOutput - a vocabulary's terms' values where a site shows
// the terms, from a theme's demo set (the vocabulary's fields, a term's
// values, a generated picture and a reference to content among them): a
// View's items' .Terms, a content page's .fieldTerms and the tag cloud have
// them (.Text, .Image, the content named - .Nodes);
// the term's page shows its fields as the set's display has them, its
// og:image from [term:field:…]; the Content API gives them as the term's
// fields.
func TestTermFieldsOutput(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: Brands\nregions:\n  - {id: sidebar, label: Sidebar}\n",
		"templates/views/makers.html": `{{define "view_makers"}}{{range .items}}<p class="row">{{.Node.Title}}:` +
			`{{range index .Terms "field_maker"}} <span class="row-maker">{{.Name}}/{{.Text "field_country"}}/{{with .Image "field_badge"}}{{.URI}}{{end}}</span>` +
			`{{range index .Nodes "field_story"}}<a class="row-story" href="{{.URL}}">{{.Title}}</a>{{end}}{{end}}</p>{{end}}{{end}}`,
		"templates/page/item.html": `{{define "page_item"}}<h1>{{.item.Node.Title}}</h1>` +
			`{{range index .fieldTerms "field_maker"}}<p class="page-maker">{{.Name}}/{{.Text "field_country"}}` +
			`{{range index .Nodes "field_story"}}/<a href="{{.URL}}">{{.Title}}</a>{{end}}</p>{{end}}{{end}}`,
		"templates/blocks/tag_cloud.html": `{{define "block_tag_cloud"}}{{range .Data}}<span class="cloud">{{.Term.Name}}/{{.Term.Text "field_country"}}</span>{{end}}{{end}}`,
		"demo/en.yaml": `site:
  theme: brands
vocabularies:
  - name: makers
    label: Makers
    path: makers
    fields:
      - {storage: field_country, label: Country, show_on_detail: true, show_label: true}
      - {storage: field_badge, label: Badge, show_on_detail: true}
      - {storage: field_story, label: Story, show_on_detail: true}
    terms:
      - name: Oakwood
        description: Chairs since 1932.
        fields: {field_country: Sweden, field_badge: {picture: 1}, field_story: story}
      - Birchworks
field_storages:
  - {name: field_country, type: text}
  - {name: field_badge, type: image}
  - {name: field_maker, type: taxonomy, vocabulary: makers}
  - {name: field_story, type: reference}
content_types:
  - name: item
    label: Item
    comments: hidden
    fields:
      - {storage: field_maker, label: Maker, show_on_detail: true}
nodes:
  - {key: chair, type: item, title: A chair, fields: {field_maker: Oakwood}}
  - {key: stool, type: item, title: A stool, fields: {field_maker: Birchworks}}
  - {key: story, type: item, title: The Oakwood story}
views:
  - name: makers
    label: Makers
    display_type: block
    theme_template: makers
    fields:
      - {builtin: title, link_to: content}
      - {storage: field_maker}
    filters:
      - {builtin: status, operator: eq, value: "1"}
blocks:
  - {region: sidebar, view: makers, title: Makers}
  - {region: sidebar, plugin: tag_cloud, vocabulary: makers, title: Cloud}
`,
	}
	for name, text := range files {
		path := filepath.Join(dir, "brands", name)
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
		s := serveSiteOpts(t, db, siteOptions{demoSet: "brands"}, "en")
		guest := s.visitor()

		// A View's items, the tag cloud: the terms with their values.
		_, home := guest.get("/")
		badge := regexp.MustCompile(`<span class="row-maker">Oakwood/Sweden/public://[^<]+/([^/<]+\.jpg)</span>`).FindStringSubmatch(home)
		if badge == nil {
			t.Errorf("a View's item's terms have no values:\n%s", home)
		}
		if !strings.Contains(home, `<span class="row-maker">Birchworks//</span></p>`) {
			t.Error("a term without values")
		}
		if !strings.Contains(home, `</span><a class="row-story" href="/item/the-oakwood-story">The Oakwood story</a></p>`) {
			t.Errorf("a View's item's term doesn't name its content:\n%s", home)
		}
		if !strings.Contains(home, `<span class="cloud">Oakwood/Sweden</span>`) {
			t.Error("the tag cloud's terms have no values")
		}
		// A content page's .fieldTerms.
		if _, page := guest.get("/item/a-chair"); !strings.Contains(page, `<p class="page-maker">Oakwood/Sweden/<a href="/item/the-oakwood-story">The Oakwood story</a></p>`) {
			t.Errorf("the content page's terms have no values:\n%s", page)
		}

		// The term's page: its fields as the set shows them; og:image.
		s.signIn()
		if resp := s.post("/admin/config/seo/term-default", url.Values{"csrf_token": {s.csrf("/admin/config/seo")}, "image_template": {"[term:field:field_badge]"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("the terms' SEO: %d", resp.StatusCode)
		}
		_, page := guest.get("/makers/oakwood")
		if !strings.Contains(page, `class="term-fields"`) || !strings.Contains(page, "Country") || !strings.Contains(page, "Sweden") ||
			!strings.Contains(page, `href="/item/the-oakwood-story"`) {
			t.Errorf("the term's page has no fields:\n%s", page)
		}
		if badge != nil && !regexp.MustCompile(`<meta property="og:image" content="https?://[^"]+/`+regexp.QuoteMeta(badge[1])+`"`).MatchString(page) {
			t.Errorf("the term's page's og:image isn't its badge %s", badge[1])
		}
		if _, page := guest.get("/makers/birchworks"); strings.Contains(page, `class="term-fields"`) || strings.Contains(page, "og:image") {
			t.Error("a term without values shows fields or an image")
		}

		// The Content API: the term's fields.
		if resp := s.post("/admin/config/content-api", url.Values{"csrf_token": {s.csrf("/admin/config/content-api")}, "guest_read": {"1"}, "token_rate": {"100"}, "guest_rate": {"100"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("the API's settings: %d", resp.StatusCode)
		}
		var vid int
		if err := db.DB.QueryRow(db.Dialect.Rebind("SELECT id FROM taxonomy_vocabulary WHERE slug = ?"), "makers").Scan(&vid); err != nil {
			t.Fatal(err)
		}
		_, terms := guest.get(fmt.Sprintf("/api/v1/vocabularies/%d/terms", vid))
		if !strings.Contains(terms, `"field_country":"Sweden"`) || !strings.Contains(terms, `"field_badge":{`) || !strings.Contains(terms, `"field_country":null`) {
			t.Errorf("the API's terms: %s", terms)
		}
		s.checkLog()
	})
}
