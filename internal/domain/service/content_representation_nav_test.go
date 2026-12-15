package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// navTaxonomy - vocabularies and their terms (each vocabulary's sorted
// as the repository sorts them: by weight, then by name).
type navTaxonomy struct {
	vocabularies entity.TaxonomyVocabularies
	terms        map[int]entity.TaxonomyTerms
}

func (n navTaxonomy) Vocabularies(context.Context) (entity.TaxonomyVocabularies, error) {
	return n.vocabularies, nil
}

func (n navTaxonomy) VocabularyByID(_ context.Context, id int) (*entity.TaxonomyVocabulary, error) {
	for _, v := range n.vocabularies {
		if v.ID == id {
			return &v, nil
		}
	}
	return nil, entity.ErrEntityNotFound
}

func (n navTaxonomy) TermByID(ctx context.Context, id int) (*entity.TaxonomyTerm, error) {
	for vid, terms := range n.terms {
		for _, t := range terms {
			if t.ID == id {
				v, _ := n.VocabularyByID(ctx, vid)
				t.Vocabulary = *v
				return &t, nil
			}
		}
	}
	return nil, entity.ErrEntityNotFound
}

func (n navTaxonomy) TermsByVocabularyID(_ context.Context, id int) (entity.TaxonomyTerms, error) {
	return n.terms[id], nil
}

// navMenus - menus and their trees.
type navMenus struct {
	defs  entity.MenuDefs
	trees map[string][]MenuTreeItem
}

func (n navMenus) Menus(context.Context) (entity.MenuDefs, error) { return n.defs, nil }

func (n navMenus) ResolvedTree(_ context.Context, name string) ([]MenuTreeItem, error) {
	return n.trees[name], nil
}

// navFixture - the representation fixture with vocabularies "Heroes" (2:
// term pages; Marvel and DC, the teams under Marvel, Iron Man under the
// Avengers, an orphan, two terms in a loop) and "Moods" (3: no pages),
// and the menu "main".
func navFixture() *ContentRepresentation {
	s, _ := representationFixture()
	term := func(id int, name string, weight, parent int) entity.TaxonomyTerm {
		return entity.TaxonomyTerm{ID: id, Name: name, Weight: weight, ParentID: parent, Slug: "heroes/" + name}
	}
	marvel := term(10, "marvel", 0, 0)
	marvel.Desc = `<p><a href="/universes">All</a></p>`
	s.d.Taxonomy = navTaxonomy{
		vocabularies: entity.TaxonomyVocabularies{
			{ID: 2, Name: "Heroes", Desc: "Who is who.", PublicTermPages: true},
			{ID: 3, Name: "Moods"},
		},
		terms: map[int]entity.TaxonomyTerms{
			2: {term(12, "avengers", 0, 10), term(14, "iron-man", 0, 12), term(16, "loop-a", 0, 17), term(17, "loop-b", 0, 16),
				marvel, term(15, "orphan", 0, 99), term(11, "dc", 1, 0), term(13, "x-men", 1, 10)},
			3: {{ID: 20, Name: "calm", Slug: "moods/calm"}},
		},
	}
	node := func(id int, title, url string, nodeID int, children ...MenuTreeItem) MenuTreeItem {
		return MenuTreeItem{ID: id, Title: title, URL: url, NodeID: nodeID, LinkType: entity.MenuLinkNode, TargetID: nodeID, Broken: url == "", Children: children}
	}
	s.d.Menus = navMenus{
		defs: entity.MenuDefs{{MachineName: "main", Label: "Main menu", Description: "At the top."}, {MachineName: "footer", Label: "Footer"}},
		trees: map[string][]MenuTreeItem{"main": {
			node(1, "Whale", "/films/whale", 7, node(2, "Sea", "/films/sea", 12)),
			node(3, "Hidden", "/films/hidden", 11, MenuTreeItem{ID: 4, Title: "Under the hidden", URL: "/under", LinkType: entity.MenuLinkURL}),
			node(5, "Gone", "", 404),
			{ID: 6, Title: "Ocean", URL: "/tags/ocean", LinkType: entity.MenuLinkTerm, TargetID: 30},
			{ID: 7, Title: "Old list", LinkType: entity.MenuLinkView, TargetID: 9, Broken: true},
			{ID: 8, Title: "Code", URL: "https://code.example.org/x", LinkType: entity.MenuLinkURL},
			{ID: 9, Title: "About", URL: "/about", LinkType: entity.MenuLinkURL},
			node(10, "Draft", "/films/draft", 8),
		}},
	}
	return s
}

// withGerman - the site in English and German: the term Marvel's name, the
// Ocean link's title translated, the About link hidden, the Whale in
// German at its own address.
func withGerman(t *testing.T) {
	entity.SetLanguagesSwitch(func() bool { return true })
	entity.SetSiteLanguages("en", []entity.SiteLanguage{{Code: "de", Prefix: "de"}})
	entity.SetTextTranslator(func(lang, kind, ref string) (string, bool) {
		switch {
		case lang == "de" && kind == entity.TextTermName && ref == "10":
			return "Marvel (de)", true
		case lang == "de" && kind == entity.TextMenuLinkTitle && ref == "6":
			return "Ozean", true
		}
		return "", false
	})
	entity.SetLanguageVisibility(func(kind, ref, lang string) bool {
		return kind != entity.VisibilityMenuLink || ref != "9" || lang != "de"
	})
	entity.SetNodeURLsInLanguage(func(_ context.Context, ids []int, lang string) map[int]string {
		if lang == "de" && slices.Contains(ids, 7) {
			return map[int]string{7: "/de/filme/wal"}
		}
		return map[int]string{}
	})
	t.Cleanup(func() {
		entity.SetNodeURLsInLanguage(nil)
		entity.SetLanguageVisibility(nil)
		entity.SetTextTranslator(nil)
		entity.SetSiteLanguages("", nil)
		entity.SetLanguagesSwitch(nil)
	})
}

// asJSON - v as JSON, its HTML as it is (as the API writes it).
func asJSON(t *testing.T, v any) string {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(buf.String())
}

// A vocabulary's terms in its tree's order with their depths and parents
// (an orphan and a loop - roots); their pages' addresses in the language,
// none for a vocabulary without term pages; the description's addresses
// absolute; a missing vocabulary - not found.
func TestContentRepresentationTerms(t *testing.T) {
	withGerman(t)
	s := navFixture()
	ctx := context.Background()
	vocabularies, err := s.Vocabularies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, vocabularies); got != `[{"id":2,"name":"Heroes","description":"Who is who.","term_pages":true},{"id":3,"name":"Moods","description":"","term_pages":false}]` {
		t.Errorf("vocabularies: %s", got)
	}

	terms, err := s.Terms(ctx, 2, RepresentOptions{BaseURL: "https://example.com/", Lang: "de"})
	if err != nil {
		t.Fatal(err)
	}
	var order []int
	for _, term := range terms {
		order = append(order, term.ID)
	}
	if !slices.Equal(order, []int{10, 12, 14, 13, 15, 11, 16, 17}) {
		t.Errorf("the tree's order: %v", order)
	}
	if got := asJSON(t, terms[0]); got != `{"id":10,"vocabulary":2,"name":"Marvel (de)","description":"<p><a href=\"https://example.com/universes\">All</a></p>",`+
		`"url":"https://example.com/de/heroes/marvel","path":"/de/heroes/marvel","parent":null,"depth":0,"weight":0,"fields":{}}` {
		t.Errorf("Marvel: %s", got)
	}
	for i, want := range []struct {
		depth  int
		parent int
	}{{0, 0}, {1, 10}, {2, 12}, {1, 10}, {0, 0}, {0, 0}, {0, 0}, {1, 16}} {
		got := terms[i]
		if got.Depth != want.depth || (got.Parent == nil) != (want.parent == 0) || (got.Parent != nil && *got.Parent != want.parent) {
			t.Errorf("term %d: depth %d, parent %v; want %d, %d", got.ID, got.Depth, got.Parent, want.depth, want.parent)
		}
	}
	if terms[1].Name != "avengers" || *terms[1].Path != "/de/heroes/avengers" {
		t.Errorf("an untranslated name, its path: %+v", terms[1])
	}

	moods, err := s.Terms(ctx, 3, RepresentOptions{})
	if err != nil || len(moods) != 1 || moods[0].URL != nil || moods[0].Path != nil || moods[0].Description != "" {
		t.Errorf("a vocabulary without term pages: %+v %v", moods, err)
	}
	if _, err := s.Terms(ctx, 77, RepresentOptions{}); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("a missing vocabulary: %v", err)
	}
}

// TestContentRepresentationTermFields - a term of a vocabulary with fields
// has its values as a content item's (every field by name, an empty one
// null); the terms of a vocabulary without fields none (TestContent-
// RepresentationTerms).
func TestContentRepresentationTermFields(t *testing.T) {
	s := navFixture()
	s.d.TermFields = NewTermFieldReader(readerTypes{vocabulary: 2, fields: entity.FieldInstanceDefs{
		{ID: 1, MachineName: "motto", FieldType: entity.FieldTypeText},
		{ID: 2, MachineName: "founded", FieldType: entity.FieldTypeNumber},
	}}, readerRecords{values: map[int]map[int]any{10: {1: "Excelsior", 2: float64(1939)}}}, nil)
	ctx := context.Background()
	terms, err := s.Terms(ctx, 2, RepresentOptions{BaseURL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range terms {
		got := asJSON(t, term.Fields)
		if want := map[bool]string{true: `{"founded":1939,"motto":"Excelsior"}`, false: `{"founded":null,"motto":null}`}[term.ID == 10]; got != want {
			t.Errorf("term %d: %s, want %s", term.ID, got, want)
		}
	}
	marvel, err := s.Term(ctx, 10, RepresentOptions{BaseURL: "https://example.com"})
	if err != nil || asJSON(t, marvel.Fields) != `{"founded":1939,"motto":"Excelsior"}` {
		t.Errorf("one term: %+v %v", marvel.Fields, err)
	}
}

// A term: its depth - its parents in its vocabulary, up to one gone;
// in the default language as entered; a missing one - not found.
func TestContentRepresentationTerm(t *testing.T) {
	withGerman(t)
	s := navFixture()
	ctx := context.Background()
	opts := RepresentOptions{BaseURL: "https://example.com"}
	ironMan, err := s.Term(ctx, 14, opts)
	if err != nil {
		t.Fatal(err)
	}
	if ironMan.Depth != 2 || ironMan.Parent == nil || *ironMan.Parent != 12 || *ironMan.URL != "https://example.com/heroes/iron-man" {
		t.Errorf("Iron Man: %s", asJSON(t, ironMan))
	}
	if marvel, _ := s.Term(ctx, 10, opts); marvel.Name != "marvel" || marvel.Parent != nil {
		t.Errorf("Marvel in English: %+v", marvel)
	}
	if orphan, _ := s.Term(ctx, 15, opts); orphan.Depth != 0 || orphan.Parent != nil {
		t.Errorf("an orphan: %+v", orphan)
	}
	if _, err := s.Term(ctx, 999, opts); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("a missing term: %v", err)
	}
}

// A menu as its pages show it in the language: no link to content the
// visitor may not view or that is gone (nor the links under it); a link
// whose View is gone - no address; an address elsewhere - as entered, no
// path; what each leads to. The menus; a missing menu - not found.
func TestContentRepresentationMenu(t *testing.T) {
	withGerman(t)
	s := navFixture()
	ctx := context.Background()
	menus, err := s.Menus(ctx)
	if err != nil || asJSON(t, menus) != `[{"name":"main","label":"Main menu","description":"At the top."},{"name":"footer","label":"Footer","description":""}]` {
		t.Errorf("menus: %s %v", asJSON(t, menus), err)
	}

	menu, err := s.Menu(ctx, "main", RepresentOptions{BaseURL: "https://example.com", Lang: "de"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"name":"main","label":"Main menu","description":"At the top.","items":[` +
		`{"id":1,"title":"Whale","url":"https://example.com/de/filme/wal","path":"/de/filme/wal","target":{"type":"content","id":7},"children":[` +
		`{"id":2,"title":"Sea","url":"https://example.com/films/sea","path":"/films/sea","target":{"type":"content","id":12},"children":[]}]},` +
		`{"id":6,"title":"Ozean","url":"https://example.com/de/tags/ocean","path":"/de/tags/ocean","target":{"type":"term","id":30},"children":[]},` +
		`{"id":7,"title":"Old list","url":null,"path":null,"target":{"type":"view","id":9},"children":[]},` +
		`{"id":8,"title":"Code","url":"https://code.example.org/x","path":null,"target":{"type":"url","id":null},"children":[]}]}`
	if got := asJSON(t, menu); got != want {
		t.Errorf("main in German:\n%s\nwant\n%s", got, want)
	}

	english, err := s.Menu(ctx, "main", RepresentOptions{BaseURL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(english.Items) != 5 || english.Items[0].URL == nil || *english.Items[0].URL != "https://example.com/films/whale" ||
		english.Items[4].Title != "About" || english.Items[1].Title != "Ocean" {
		t.Errorf("main in English: %s", asJSON(t, english))
	}
	if _, err := s.Menu(ctx, "nope", RepresentOptions{}); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("a missing menu: %v", err)
	}
	// A link to a draft: only with Unpublished.
	preview, err := s.Menu(ctx, "main", RepresentOptions{BaseURL: "https://example.com", User: &entity.User{ID: 5}, Unpublished: true})
	if err != nil {
		t.Fatal(err)
	}
	if last := preview.Items[len(preview.Items)-1]; len(preview.Items) != 6 || last.Title != "Draft" {
		t.Errorf("with Unpublished: %s", asJSON(t, preview))
	}
}
