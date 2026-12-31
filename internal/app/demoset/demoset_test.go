package demoset

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kosatka-cms/kosatka/internal/paths"
)

// TestSetsLoad - every set in every language loads and checks, the
// embedded ones and the tests' (testdata); a language the set hasn't and
// a set there isn't are errors.
func TestSetsLoad(t *testing.T) {
	loadAll := func() {
		t.Helper()
		for _, name := range Names() {
			for _, lang := range Languages(name) {
				if _, err := Load(name, lang); err != nil {
					t.Errorf("%s/%s: %v", name, lang, err)
				}
			}
		}
	}
	loadAll()
	defer UseSets(os.DirFS("testdata"))()
	if !slices.Equal(Names(), []string{"fixture"}) || !slices.Equal(Languages("fixture"), []string{"en"}) {
		t.Fatalf("the tests' sets: %v %v", Names(), Languages("fixture"))
	}
	loadAll()
	if _, err := Load("fixture", "xx"); err == nil || !strings.Contains(err.Error(), "has no") {
		t.Errorf("a language the set hasn't: %v", err)
	}
	if _, err := Load("missing", "en"); err == nil || !strings.Contains(err.Error(), "no demo set") {
		t.Errorf("a set there isn't: %v", err)
	}
}

// dated - a set with date fields without an end, with one if wanted and
// with one required, up to the fields of its node.
const dated = `field_storages:
  - {name: field_day, type: date}
  - {name: field_days, type: date, config: {date_time: optional, date_end: optional}}
  - {name: field_term, type: date, multiple: true, config: {date_end: required}}
nodes: [{key: n, type: page, title: T, fields: `

// TestParseChecks - what the check refuses: unknown keys, repeated
// names, references to what the set hasn't.
func TestParseChecks(t *testing.T) {
	for name, c := range map[string]struct{ yaml, want string }{
		"unknown key":       {"site: {theme: x}\nwhatever: 1\n", "whatever"},
		"repeated user":     {"users: [a, a]\n", `user "a"`},
		"no vocabulary":     {"field_storages: [{name: f, type: taxonomy, vocabulary: nope}]\n", `no vocabulary "nope"`},
		"list no options":   {"field_storages: [{name: f, type: list}]\n", "without options"},
		"date":              {dated + "{field_days: tomorrow}}]\n", `node "n": field_days: a date, not "tomorrow"`},
		"date end first":    {dated + "{field_days: {start: +3d, end: +2d}}}]\n", "the end (+2d) is before the start (+3d)"},
		"date end nowhere":  {dated + "{field_day: {start: +2d, end: +3d}}}]\n", "field_day: an end, and the field has none"},
		"date no end":       {dated + "{field_term: [{start: +2d, end: +3d}, +5d]}}]\n", "field_term: no end, and the field requires one"},
		"bad ago":           {"nodes: [{key: n, type: page, title: T, ago: yesterday}]\n", `ago "yesterday"`},
		"comment author":    {"nodes: [{key: n, type: page, title: T, comments: [{author: ghost, body: hi}]}]\n", `no user "ghost"`},
		"author":            {"nodes: [{key: n, type: page, title: T, author: ghost}]\n", `no user "ghost"`},
		"block two kinds":   {"blocks: [{region: sidebar, view: v, plugin: search_form}]\n", "one of view, plugin or body"},
		"block no region":   {"blocks: [{body: hi}]\n", "a region"},
		"block two places":  {"blocks: [{region: sidebar, body: hi, types: [t], pages: [/a]}]\n", "one of visibility, types or pages"},
		"menu node":         {"menus: [{name: m, links: [{title: T, node: nope}]}]\n", `no node "nope"`},
		"menu term":         {"vocabularies: [{name: v, label: V, terms: [a]}]\nmenus: [{name: m, links: [{title: T, term: v/b}]}]\n", `no term "v/b"`},
		"term value":        {"field_storages: [{name: f, type: text}]\nvocabularies: [{name: v, label: V, terms: [{name: a, fields: {f: x}}]}]\n", `vocabulary "v": term "a": f: no field of the vocabulary`},
		"term date":         {"field_storages: [{name: f, type: date}]\nvocabularies: [{name: v, label: V, fields: [{storage: f}], terms: [{name: a, fields: {f: soon}}]}]\n", `term "a": f: a date, not "soon"`},
		"vocabulary style":  {"vocabularies: [{name: v, label: V, fields: [{storage: f, detail_image_style: nope}]}]\n", `no image style "nope"`},
		"node term":         {"vocabularies: [{name: v, label: V, terms: [a]}]\nfield_storages: [{name: f, type: taxonomy, vocabulary: v}]\nnodes: [{key: n, type: t, title: T, fields: {f: [a, b]}}]\n", `node "n": f: no term "b" in vocabulary "v"`},
		"view field":        {"views: [{name: v, fields: [{builtin: title, storage: f}]}]\n", "a storage or a built-in"},
		"view builtin":      {"views: [{name: v, fields: [{builtin: nope}]}]\n", `no built-in field "nope"`},
		"filter builtin":    {"views: [{name: v, filters: [{builtin: nope}]}]\n", `no built-in filter "nope"`},
		"sort builtin":      {"views: [{name: v, sorts: [{builtin: view_count}]}]\n", `no built-in sort "view_count"`},
		"sort no label":     {"views: [{name: v, sorts: [{builtin: title, exposed: t}]}]\n", `sort offered as "t"`},
		"sort key twice":    {"views: [{name: v, sorts: [{builtin: title, exposed: t, exposed_label: A}, {builtin: views, exposed: t, exposed_label: B}]}]\n", `sort offered as "t"`},
		"view dates":        {"field_storages: [{name: f, type: text}]\nviews: [{name: v, each_date: f}]\n", `each_date: no date field storage "f"`},
		"filter counts":     {"views: [{name: v, filters: [{builtin: title, operator: contains, exposed: q, option_counts: true}]}]\n", "option_counts: the filter on title offers visitors no choice"},
		"filter slider":     {"field_storages: [{name: f, type: text}]\nviews: [{name: v, filters: [{storage: f, operator: eq, exposed: q, show_slider: true}]}]\n", "show_slider: the filter on f isn't a"},
		"filter range":      {"field_storages: [{name: f, type: text}]\nviews: [{name: v, filters: [{storage: f, operator: eq, exposed: q, show_range: true}]}]\n", "show_range: the filter on f isn't a number filter"},
		"filter no terms":   {"field_storages: [{name: f, type: list, options: [{value: a, label: A}]}, {name: p, type: image}]\nviews: [{name: v, filters: [{storage: f, operator: eq, exposed: q, option_image: p}]}]\n", "option_image: the filter on f offers visitors no terms"},
		"filter image":      {"vocabularies: [{name: w, label: W}]\nfield_storages: [{name: f, type: taxonomy, vocabulary: w}, {name: p, type: image}]\nviews: [{name: v, filters: [{storage: f, operator: in, exposed: q, option_image: p}]}]\n", `the vocabulary of f has no image field "p"`},
		"filter style":      {"vocabularies: [{name: w, label: W, fields: [{storage: p}]}]\nfield_storages: [{name: f, type: taxonomy, vocabulary: w}, {name: p, type: image}]\nviews: [{name: v, filters: [{storage: f, operator: in, exposed: q, option_image: p, option_image_style: nope}]}]\n", `option_image_style: no image style "nope"`},
		"filter style only": {"views: [{name: v, filters: [{builtin: title, operator: contains, exposed: q, option_image_style: card}]}]\n", "option_image_style: the filter on title has no option_image"},
		"view vocabulary":   {"views: [{name: v, term_vocabularies: [nope]}]\n", `no vocabulary "nope"`},
		"view base":         {"views: [{name: v, base: comment}]\n", `base "comment": content or term`},
		"terms attached":    {"views: [{name: v, base: term, display_type: attachment}]\n", "a View of terms is a page or a block"},
		"terms by title":    {"views: [{name: v, base: term, display_type: block, fields: [{builtin: title}]}]\n", "field title: not one of what the View lists"},
		"terms by a field":  {"field_storages: [{name: f, type: text}]\nviews: [{name: v, base: term, display_type: block, filters: [{storage: f, operator: eq}]}]\n", "filter f: not one of what the View lists"},
		"content by name":   {"views: [{name: v, sorts: [{builtin: term_name, direction: asc}]}]\n", "sort term_name: not one of what the View lists"},
		"content counts":    {"views: [{name: v, count_types: [page]}]\n", "count_types and link_view are a View of terms'"},
		"counts nothing":    {"views: [{name: v, base: term, display_type: block, count_types: [nope]}]\n", `count_types: no content type "nope"`},
		"links nowhere":     {"views: [{name: v, base: term, display_type: block, link_view: w}]\n", `link_view: no view "w"`},
		"links to a block":  {"views: [{name: v, base: term, display_type: block, link_view: w}, {name: w, display_type: block}]\n", `link_view "w": not a page of content`},
		"sorted by a field": {"vocabularies: [{name: w, label: W, fields: [{storage: f}]}]\nfield_storages: [{name: f, type: number}]\nviews: [{name: v, base: term, display_type: block, sorts: [{storage: f, direction: asc}]}]\n", "sort f: not one of what the View lists"},
		"terms vocabulary":  {"views: [{name: v, base: term, display_type: page, filters: [{builtin: term_vocabulary, operator: in, value: \"w, nope\"}]}]\nvocabularies: [{name: w, label: W}]\n", `term_vocabulary: no vocabulary "nope"`},
		"type image style":  {"content_types: [{name: t, comments: open, fields: [{storage: f, list_image_style: nope}]}]\n", `no image style "nope"`},
		"format the core's": {"text_formats: [{name: basic_html, label: B}]\n", "the core's"},
		"format name":       {"text_formats: [{name: Code-HTML, label: C}]\n", "a machine name"},
		"format no label":   {"text_formats: [{name: code_html}]\n", "no label"},
		"format script":     {"text_formats: [{name: code_html, label: C, allowed_tags: p SCRIPT}]\n", "no script or style"},
		"format twice":      {"text_formats: [{name: c, label: C}, {name: c, label: D}]\n", `text format "c"`},
		"type format":       {"content_types: [{name: t, comments: open, fields: [{storage: f, text_formats: [basic_html, nope]}]}]\n", `no text format "nope"`},
		"crumb no type":     {"menus: [{name: m, links: [{title: T, url: /t}]}]\nbreadcrumbs: [{menu: m, link: T}]\n", "breadcrumb 1 (): no content type"},
		"crumb no menu":     {"breadcrumbs: [{type: page, menu: main, link: T}]\n", `breadcrumb 1 (page): no menu "main" in the set`},
		"crumb no link":     {"menus: [{name: m, links: [{title: T, url: /t}]}]\nbreadcrumbs: [{type: page, menu: m, link: U}]\n", `no link "U" in menu "m"`},
		"crumb no terms":    {"menus: [{name: m, links: [{title: T, url: /t}]}]\nbreadcrumbs: [{type: page, menu: m, link: T, field: f}]\n", "field and terms go together"},
		"crumb no field":    {"menus: [{name: m, links: [{title: T, url: /t}]}]\nbreadcrumbs: [{type: page, menu: m, link: T, field: f, terms: [a]}]\n", `no taxonomy field storage "f" in the set`},
		"crumb term":        {"vocabularies: [{name: v, label: V, terms: [a]}]\nfield_storages: [{name: f, type: taxonomy, vocabulary: v}]\nmenus: [{name: m, links: [{title: T, url: /t}]}]\nbreadcrumbs: [{type: page, menu: m, link: T, field: f, terms: [a, b]}]\n", `breadcrumb 1 (page): no term "b" in vocabulary "v"`},
	} {
		_, err := Parse([]byte(c.yaml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// TestTermScalarOrMapping - a term is its name, or a mapping with a
// description.
func TestTermScalarOrMapping(t *testing.T) {
	s, err := Parse([]byte("vocabularies: [{name: v, label: V, terms: [a, {name: b, description: Bee}]}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	terms := s.Vocabularies[0].Terms
	if len(terms) != 2 || terms[0].Name != "a" || terms[1].Name != "b" || terms[1].Description != "Bee" {
		t.Errorf("terms: %+v", terms)
	}
}

// TestTypePreview - a type's form previews unless "preview: false".
func TestTypePreview(t *testing.T) {
	s, err := Parse([]byte("content_types: [{name: a, label: A, comments: open}, {name: b, label: B, comments: open, preview: false}, {name: c, label: C, comments: open, preview: true}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := []bool{s.ContentTypes[0].NoPreview(), s.ContentTypes[1].NoPreview(), s.ContentTypes[2].NoPreview()}; !slices.Equal(got, []bool{false, true, false}) {
		t.Errorf("NoPreview: %v", got)
	}
}

// TestParseAgo - days, hours and minutes before the install.
func TestParseAgo(t *testing.T) {
	for in, want := range map[string]string{"": "0s", "3d": "72h0m0s", "2d5h": "53h0m0s", "45m": "45m0s"} {
		d, err := parseAgo(in)
		if err != nil || d.String() != want {
			t.Errorf("%q: %v %v, want %s", in, d, err, want)
		}
	}
	if _, err := parseAgo("5 days"); err == nil {
		t.Error("5 days accepted")
	}
}

// TestSetPictures - an image field's {file: …} and a module's content's:
// a path inside the set's directory in a picture's format; Load wants
// the file there and an image; Pictures lists them.
func TestSetPictures(t *testing.T) {
	for _, bad := range []string{"../out.jpg", "/abs.png", "notes.txt", "images/x.gif"} {
		_, err := Parse([]byte("nodes: [{key: a, type: page, title: A, fields: {field_image: {file: " + bad + "}}}]\n"))
		if err == nil || !strings.Contains(err.Error(), "picture") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	defer UseSets(os.DirFS("testdata"))()
	s, err := Load("fixture", "en")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Pictures(); !slices.Equal(got, []string{"images/river.png"}) {
		t.Errorf("pictures (a node's and a gallery's, once): %v", got)
	}
	term := "field_storages: [{name: f, type: image}]\nvocabularies: [{name: v, label: V, fields: [{storage: f}], terms: [{name: a, fields: {f: {file: ../x.jpg}}}]}]\n"
	if _, err := Parse([]byte(term)); err == nil || !strings.Contains(err.Error(), `term "a": f: picture`) {
		t.Errorf("a term's picture outside the set: %v", err)
	}
	if _, err := Parse([]byte("modules: {galleries: {pictures: [{title: T, file: ../x.jpg}]}}\n")); err == nil || !strings.Contains(err.Error(), "modules: galleries: picture") {
		t.Errorf("a module's picture outside the set: %v", err)
	}
	pdf := []byte("%PDF-1.4\n")
	missing := fstest.MapFS{"images/river.png": {Data: []byte("not a picture")}, "docs/notes.pdf": {Data: pdf}}
	if errs := s.CheckFiles(missing); len(errs) != 1 || !strings.Contains(errs[0].Error(), "not an image") {
		t.Errorf("a file that isn't an image: %v", errs)
	}
	if errs := s.CheckFiles(fstest.MapFS{}); len(errs) != 2 || !strings.Contains(errs[0].Error(), "not in the set's directory") || !strings.Contains(errs[1].Error(), "document") {
		t.Errorf("missing files: %v", errs)
	}
}

// TestSetDocuments - a file field's {file: …}: a path inside the set's
// directory of a format a file field allows; Load wants it there and not
// a page or a script; Documents lists them, Pictures doesn't.
func TestSetDocuments(t *testing.T) {
	const head = "field_storages: [{name: field_doc, type: file}]\nnodes: [{key: a, type: page, title: A, fields: {field_doc: {file: "
	for _, bad := range []string{"../out.pdf", "docs/page.html", "docs/run.exe", "docs/notes"} {
		_, err := Parse([]byte(head + bad + "}}}]\n"))
		if err == nil || !strings.Contains(err.Error(), "document") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	defer UseSets(os.DirFS("testdata"))()
	s, err := Load("fixture", "en")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Documents(); !slices.Equal(got, []string{"docs/notes.pdf"}) {
		t.Errorf("documents: %v", got)
	}
	if slices.Contains(s.Pictures(), "docs/notes.pdf") {
		t.Errorf("a document among the pictures: %v", s.Pictures())
	}
	png, err := os.ReadFile("testdata/sets/fixture/images/river.png")
	if err != nil {
		t.Fatal(err)
	}
	page := fstest.MapFS{"images/river.png": {Data: png}, "docs/notes.pdf": {Data: []byte("<!DOCTYPE html><script>alert(1)</script>")}}
	if errs := s.CheckFiles(page); len(errs) != 1 || !strings.Contains(errs[0].Error(), "a page, a script or a program") {
		t.Errorf("a page sent as a PDF: %v", errs)
	}
}

// TestThemeSet - a theme's own demo set (<theme>/demo/<lang>.yaml): listed
// by the theme's name, put in that theme unless it names one, marked as
// a theme's (its absent modules skipped on install - Absent lists them);
// an embedded set of the same name hides it; Regions - where its blocks
// and menus go.
func TestThemeSet(t *testing.T) {
	defer UseSets(os.DirFS("testdata"))()
	themesDir := t.TempDir()
	paths.SetThemesDir(themesDir)
	t.Cleanup(func() { paths.SetThemesDir("") })
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(themesDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sand/theme.yaml", "name: Sand\n")
	write("sand/demo/en.yaml", "blocks:\n  - {region: hero, body: <p>Hi</p>}\n  - {region: sidebar, body: <p>Side</p>}\nmenus:\n  - {name: m, label: M, region: hero}\n")
	write("sand/demo/de.yaml", "site: {theme: other}\n")
	write("sand/demo/es.yaml", "modules:\n  forms: {title: Hola}\n  forum: {topics: []}\n")
	write("plain/theme.yaml", "name: Plain\n")
	write("fixture/demo/en.yaml", "whatever: 1\n")

	if got := Names(); !slices.Equal(got, []string{"fixture", "sand"}) {
		t.Fatalf("names: %v", got)
	}
	if got := Languages("sand"); !slices.Equal(got, []string{"de", "en", "es"}) {
		t.Errorf("languages: %v", got)
	}
	en, err := Load("sand", "en")
	if err != nil {
		t.Fatal(err)
	}
	if en.Site.Theme != "sand" {
		t.Errorf("a theme's set's theme: %q, want sand", en.Site.Theme)
	}
	if got := en.Regions(); !slices.Equal(got, []string{"hero", "sidebar"}) {
		t.Errorf("regions: %v", got)
	}
	if de, err := Load("sand", "de"); err != nil || de.Site.Theme != "other" {
		t.Errorf("a set naming its theme: %+v %v", de, err)
	}
	if !en.FromTheme {
		t.Error("a theme's set isn't marked as one")
	}
	es, err := Load("sand", "es")
	if err != nil {
		t.Fatal(err)
	}
	if got := es.Absent(func(m string) bool { return m == "forms" }); !slices.Equal(got, []string{"forum"}) {
		t.Errorf("absent modules: %v, want [forum]", got)
	}
	fixture, err := Load("fixture", "en")
	if err != nil {
		t.Errorf("the embedded fixture, not the theme's broken one: %v", err)
	} else if fixture.FromTheme {
		t.Error("an engine's set marked as a theme's")
	}
	if _, err := Load("plain", "en"); err == nil {
		t.Error("a theme without a demo set loads")
	}
}
