//go:build dbintegration

package transfer

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestTransferRules - a rule for the same content is the same rule, so is
// one that does the same for other terms; a breadcrumb rule follows its
// link. One whose terms are gone isn't in the file.
func TestTransferRules(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db)
		s.apply(fixture(t))
		before, err := s.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f := fixture(t)
		sicily := TermRef{"cuisines", "kitchen/sicily"}
		f.SEORules[0].Terms = []TermRef{sicily}
		f.SEORules[1].Title = "Another title"
		f.SEORules = append(f.SEORules, SEORule{RuleContent: RuleContent{ContentType: "club_talk"}, Description: "Talks", Weight: 1})
		// The link goes to the top, and the rule with it.
		club := &f.Menus[0]
		link := club.Links[0].Links[0]
		club.Links[0].Links = club.Links[0].Links[1:]
		club.Links = append(club.Links, link)
		f.Breadcrumbs[0].Link = "club: Sicily"
		f.nameThings()

		p := s.apply(f)
		const italian = "dish: club_cuisine kitchen/europe, kitchen/italy"
		if c := change(t, p, KindSEORule, italian); c.Status != Changed || len(c.Differences) != 1 || c.Differences[0].Key != "terms" {
			t.Errorf("the rule with other terms: %+v", c)
		}
		if again := s.compare(f); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}
		after, err := s.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		const ofSicily = "dish: club_cuisine kitchen/sicily"
		if was, now := before.seoRules[italian], after.seoRules[ofSicily]; was.ID == 0 || was.ID != now.ID {
			t.Errorf("the rule with other terms: ID %d, was %d", now.ID, was.ID)
		}
		if was, now := before.seoRules["dish"], after.seoRules["dish"]; was.ID != now.ID || now.TitleTemplate != "Another title" {
			t.Errorf("the rule with another title: %+v, was %+v", now, was)
		}
		if got := after.seoRules["club_talk"]; got.Weight != 1 {
			t.Errorf("a new rule's place: %+v", got)
		}
		if was, now := before.breadcrumbs[ofSicily], after.breadcrumbs[ofSicily]; was.ID != now.ID || was.MenuLinkID != now.MenuLinkID || now.MenuLinkID != after.links["club: Sicily"].ID {
			t.Errorf("the breadcrumb rule: %+v, was %+v", now, was)
		}

		if err := s.taxonomy.DeleteTerm(ctx, after.terms[sicily.name()].ID); err != nil {
			t.Fatal(err)
		}
		got := s.export()
		for _, section := range []string{SectionSEO, SectionBreadcrumbs} {
			if !slices.ContainsFunc(got.LeftOut, func(l LeftOut) bool {
				return l.Section == section && strings.HasPrefix(l.Name, "dish: club_cuisine") && strings.Contains(l.Setting, "matches nothing")
			}) {
				t.Errorf("%s: a rule without terms isn't told: %+v", section, got.LeftOut)
			}
		}
	})
}

// TestTransferSearch - a type the search doesn't take keeps its settings,
// the others their order.
func TestTransferSearch(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db)
		s.apply(fixture(t))
		f := fixture(t)
		f.SearchTypes[0].Enabled, f.SearchTypes[1].Enabled = false, true
		f.Search.CategoriesMenu = ""
		p := s.apply(f)
		if c := change(t, p, KindSearchType, "dish"); !strings.Contains(c.Warnings.String(), "no longer finds") {
			t.Errorf("a type taken out of the search: %q", c.Warnings)
		}
		types, err := s.searchConfig.SearchTypes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(types) != 2 || types[0].NodeType != "dish" || types[0].Enabled || types[0].Limit != 7 || types[0].ImageField != "club_photo" ||
			types[0].BadgeVocabularyID == 0 || !types[1].Enabled {
			t.Errorf("the searched types: %+v", types)
		}
		settings, err := s.searchConfig.SearchSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if *settings != (entity.SearchSettings{PlaceholderImage: "/static/dish.png"}) {
			t.Errorf("the search's settings: %+v", settings)
		}
	})
}

// TestTransferRestRefused - what of the profile fields, SEO, breadcrumbs
// and the search can't be applied, and why.
func TestTransferRestRefused(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		f := fixture(t)
		f.ProfileFields = []ProfileField{{Name: "club since", Label: "Since", MaxLen: 10}, {Name: "club_motto", Label: "Motto"}}
		f.SEOTemplates = []SEOTemplate{
			{Pages: "covers", Title: "x"},
			{Pages: "content", ContentType: "cooking_step", Title: "x"},
			{Pages: "terms", Vocabulary: "nowhere", Title: "x"},
			{Pages: "terms", Image: "[term:field:club_photo]", SchemaType: "Article"},
			{Pages: "content", SchemaType: entity.SchemaNone},
			{Pages: "content", ContentType: "dish", SchemaType: "Article", SchemaProps: map[string]string{"sku": "1"}, Title: "[node:field:no_such]"},
			{Pages: "content", ContentType: "club_talk", SchemaType: entity.SchemaNone, Title: "[node:field:no_such|node:title]"},
			{Pages: "front", SchemaType: "Article", Title: "x"},
			{Pages: "front", Vocabulary: "cuisines", Title: "x"},
		}
		f.SEORules = []SEORule{
			{RuleContent: RuleContent{ContentType: "no_such"}, Title: "x"},
			{RuleContent: RuleContent{ContentType: "club_talk"}},
			{RuleContent: RuleContent{ContentType: "dish", Field: "club_text", Terms: []TermRef{{"cuisines", "kitchen/italy"}}}, Title: "x"},
			{RuleContent: RuleContent{ContentType: "dish", Field: "club_cuisine"}, Title: "x"},
			{RuleContent: RuleContent{ContentType: "dish", Field: "club_cuisine", Terms: []TermRef{{"seasons", "winter"}}}, Title: "x"},
			{RuleContent: RuleContent{ContentType: "dish", Field: "club_cuisine", Terms: []TermRef{{"cuisines", "kitchen/spain"}}}, Title: "x"},
		}
		f.Breadcrumbs = []BreadcrumbRule{{RuleContent: RuleContent{ContentType: "dish"}, Link: "club: No such"}}
		f.SearchTypes = []SearchType{
			{ContentType: "no_such", Enabled: true},
			{ContentType: "club_talk", MatchFields: []string{"club_text"}, Enabled: true},
			{ContentType: "dish", ImageField: "club_text", Limit: -1, BadgeVocabulary: "nowhere", Enabled: true},
		}
		f.Search.CategoriesMenu = "nowhere"
		f.nameThings()
		p, err := s.Apply(context.Background(), f, s.opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []struct {
			kind       Kind
			name, want string
		}{
			{KindProfileField, "club since", "the name: "},
			{KindProfileField, "club_motto", "max_len 0"},
			{KindSEOTemplate, "covers", `pages "covers"`},
			{KindSEOTemplate, "content: cooking_step", `no content type "cooking_step"`},
			{KindSEOTemplate, "terms: nowhere", `no vocabulary "nowhere"`},
			{KindSEOTemplate, "terms", "have no schema.org type"},
			{KindSEOTemplate, "content", `schema_type "none"`},
			{KindSEOTemplate, "content: dish", `"sku" is none of its`},
			{KindSEOTemplate, "front", "the front page has no schema.org type"},
			{KindSEOTemplate, "front: cuisines", "of no content type or vocabulary"},
			{KindSEORule, "no_such", `no content type "no_such"`},
			{KindSEORule, "club_talk", "neither a title nor a description"},
			{KindSEORule, "dish: club_text kitchen/italy", `no field of terms "club_text"`},
			{KindSEORule, "dish: club_cuisine ", "matches nothing"},
			{KindSEORule, "dish: club_cuisine winter", `of the vocabulary "cuisines", not "seasons"`},
			{KindSEORule, "dish: club_cuisine kitchen/spain", `no term "kitchen/spain"`},
			{KindBreadcrumb, "dish", `no menu link "club: No such"`},
			{KindSearchType, "no_such", `no content type "no_such"`},
			{KindSearchType, "club_talk", `no text field "club_text"`},
			{KindSearchType, "dish", `no image field "club_text"`},
			{KindSearchType, "dish", "limit: not negative"},
			{KindSearchType, "dish", `no vocabulary "nowhere"`},
			{KindSearch, "settings", `no menu "nowhere"`},
		} {
			if c := change(t, p, w.kind, w.name); c.Applied() || !strings.Contains(c.Problems.String(), w.want) {
				t.Errorf("%s %s: the problems %q, want %q", w.kind, w.name, c.Problems, w.want)
			}
		}
		if c := change(t, p, KindSEOTemplate, "content: club_talk"); c.Warnings.String() != `no field "no_such" here: its token is empty` {
			t.Errorf("a token of a field that isn't here: %q", c.Warnings)
		}
		got := s.export()
		if len(got.SEOTemplates) != 1 || len(got.SEORules)+len(got.Breadcrumbs)+len(got.SearchTypes)+len(got.ProfileFields) != 0 || got.Search.CategoriesMenu != "" {
			t.Errorf("what can't be applied is: %+v", got)
		}
	})
}
