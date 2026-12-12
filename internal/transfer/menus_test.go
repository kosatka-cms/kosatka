package transfer

import (
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// linkKeys - the names of the menu's links, in their order.
func linkKeys(m *Menu) []string {
	var out []string
	for _, l := range m.allLinks() {
		out = append(out, l.key)
	}
	return out
}

// TestNameLinks - a link is named by its way from the top; the second of
// the same gets a number, and those below it go by that.
func TestNameLinks(t *testing.T) {
	m := &Menu{Name: "main", Links: []MenuLink{
		{Title: "About ", Links: []MenuLink{{Title: "Team"}, {Title: "Team"}}},
		{Title: "About", Links: []MenuLink{{Title: "Team"}}},
	}}
	m.nameLinks()
	want := []string{"main: About", "main: About / Team", "main: About / Team (2)", "main: About (2)", "main: About (2) / Team"}
	if got := linkKeys(m); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestAlignLinks - a link is found here by its target or its title at its
// place, or by both elsewhere in the menu; one found keeps its name here.
func TestAlignLinks(t *testing.T) {
	here := &Menu{Name: "main", Links: []MenuLink{
		{Title: "News", URL: "/news"},
		{Title: "About", Content: "about", Links: []MenuLink{{Title: "Team", URL: "/team"}, {Title: "Jobs", URL: "/jobs"}}},
		{Title: "Shop", URL: "/shop"},
	}}
	here.nameLinks()
	for _, c := range []struct {
		name string
		file []MenuLink
		want []string
	}{
		{"as here, in another order", []MenuLink{{Title: "Shop", URL: "/shop"}, {Title: "News", URL: "/news"}}, []string{"main: Shop", "main: News"}},
		{"another title", []MenuLink{{Title: "Latest", URL: "/news"}}, []string{"main: News"}},
		{"another target", []MenuLink{{Title: "News", URL: "/blog"}}, []string{"main: News"}},
		{"titles changed places: the targets tell", []MenuLink{{Title: "Shop", URL: "/news"}, {Title: "News", URL: "/shop"}}, []string{"main: News", "main: Shop"}},
		{"moved to the top", []MenuLink{{Title: "Team", URL: "/team"}}, []string{"main: About / Team"}},
		{"moved below a new one", []MenuLink{{Title: "More", URL: "/more", Links: []MenuLink{{Title: "Jobs", URL: "/jobs"}}}}, []string{"main: More", "main: About / Jobs"}},
		{"another of the title elsewhere is new", []MenuLink{{Title: "Team", URL: "/another"}}, []string{"main: Team"}},
		{"below a renamed one", []MenuLink{{Title: "Us", Content: "about", Links: []MenuLink{{Title: "Team", URL: "/our-team"}}}}, []string{"main: About", "main: About / Team"}},
		{"twice in the file", []MenuLink{{Title: "News", URL: "/news"}, {Title: "News", URL: "/news"}}, []string{"main: News", "main: News (2)"}},
	} {
		file := &Menu{Name: "main", Links: c.file}
		file.nameLinks()
		alignLinks(here, file)
		if got := linkKeys(file); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestMenuLinks - the links as a file has them: each target by its name;
// one whose target is gone isn't written, nor are those below it.
func TestMenuLinks(t *testing.T) {
	id := func(n int) *int { return &n }
	h := &snapshot{
		termRefs: map[int]TermRef{5: {Vocabulary: "tags", Slug: "tags/go"}},
		displays: map[string]entity.ViewDisplayDef{"news": {ID: 7}},
	}
	got := h.menuLinks(map[int]entity.MenuLinkDefs{
		0: {
			{ID: 1, Title: "Address", LinkType: entity.MenuLinkURL, LinkURL: "/a", Enabled: true},
			{ID: 2, Title: "Content", LinkType: entity.MenuLinkNode, LinkNodeID: id(3), Weight: 4},
			{ID: 3, Title: "Gone", LinkType: entity.MenuLinkNode, LinkNodeID: id(4)},
			{ID: 4, Title: "No term", LinkType: entity.MenuLinkTerm, LinkTermID: id(6)},
			{ID: 5, Title: "No View", LinkType: entity.MenuLinkView},
		},
		1: {{ID: 6, Title: "Term", LinkType: entity.MenuLinkTerm, LinkTermID: id(5)}, {ID: 7, Title: "View", LinkType: entity.MenuLinkView, LinkViewID: id(7)}},
		3: {{ID: 8, Title: "Below", LinkURL: "/b"}},
	}, 0, map[int]string{3: "about"})
	m := &Menu{Name: "main", Links: got}
	m.nameLinks()
	lost := 0
	for _, l := range m.allLinks() {
		if l.lost {
			lost++
		}
	}
	if len(m.allLinks()) != 8 || lost != 3 {
		t.Errorf("%d links, %d lost: %q", len(m.allLinks()), lost, linkKeys(m))
	}
	m.Links = withoutLost(m.Links)
	var kept []string
	for _, l := range m.allLinks() {
		kept = append(kept, l.Title+": "+l.target())
	}
	if want := []string{"Address: url /a", "Term: term " + TermRef{"tags", "tags/go"}.name(), "View: view news", "Content: content about"}; !slices.Equal(kept, want) {
		t.Errorf("%q, want %q", kept, want)
	}
}

// TestDropLostLinks - a rule follows its link when one of the same title is
// taken out before it, and goes with a link taken out.
func TestDropLostLinks(t *testing.T) {
	f := &File{Menus: []Menu{{Name: "main", Links: []MenuLink{{Title: "News", lost: true}, {Title: "News", URL: "/news"}}}}}
	f.nameThings()
	f.Breadcrumbs = []BreadcrumbRule{
		{RuleContent: RuleContent{ContentType: "article"}, Link: "main: News (2)"},
		{RuleContent: RuleContent{ContentType: "page"}, Link: "main: News"},
	}
	f.dropLostLinks()
	if len(f.Breadcrumbs) != 1 || f.Breadcrumbs[0].Link != "main: News" || f.Breadcrumbs[0].ContentType != "article" {
		t.Errorf("%+v", f.Breadcrumbs)
	}
	if len(f.LeftOut) != 1 || f.LeftOut[0].Section != SectionBreadcrumbs {
		t.Errorf("left out %+v", f.LeftOut)
	}
}
