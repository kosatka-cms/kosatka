//go:build dbintegration

package transfer

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// display creates a display as the admin does: the engine names it.
func (s *testSite) display(label string, typ entity.ViewDisplayType, path string) entity.ViewDisplayDef {
	s.t.Helper()
	d, err := s.views.CreateView(context.Background(), entity.ViewDisplayDef{
		Label: label, BaseEntity: entity.ViewBaseEntityContent, DisplayType: typ, URLPath: path, Status: 1, CreatedBy: s.opts.User,
		DisplayStyle: entity.ViewDisplayStyleList, GridColumns: 1, PageSize: 10, CarouselSlidesPerView: 1, CarouselEffect: "slide",
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return *d
}

// byLabel - the site's display labelled label.
func (s *testSite) byLabel(label string) entity.ViewDisplayDef {
	s.t.Helper()
	h, err := s.snapshot(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, d := range h.displays {
		if d.Label == label {
			return d
		}
	}
	s.t.Fatalf("no display %q", label)
	return entity.ViewDisplayDef{}
}

// published - what visitors see of the display: its settings and how many
// filters.
func (s *testSite) published(d entity.ViewDisplayDef) (entity.ViewSnapshotSettings, int) {
	s.t.Helper()
	snap, err := s.views.DecodePublishedSnapshot(d)
	if err != nil {
		s.t.Fatalf("%s: %v", d.Label, err)
	}
	return snap.Settings, len(snap.Filters)
}

// TestTransferViews - displays named by the engine, by numbers that are
// others' on the second site, come to it: the same address is the same
// display, the rest get names of their labels, and what refers to them
// follows. What is applied is published.
func TestTransferViews(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		first, second := newTestSite(t, db), newTestSite(t, db.Another(t))

		news := first.display("News", entity.ViewDisplayTypePage, "news")
		status := string(entity.ViewFilterBuiltinStatus)
		if err := first.views.SetRows(ctx, news.ID, entity.ViewFilterDefs{{BuiltinField: entity.ViewFilterBuiltinField(status), Operator: entity.ViewFilterOperatorEq, Value: "1"}},
			nil, entity.ViewFieldDefs{{BuiltinField: entity.ViewFieldBuiltinTitle}}); err != nil {
			t.Fatal(err)
		}
		latest, err := first.views.CloneDisplay(ctx, news.ID, first.opts.User)
		if err != nil {
			t.Fatal(err)
		}
		latest.Label, latest.DisplayType = "Latest", entity.ViewDisplayTypeBlock
		if latest, err = first.views.UpdateView(ctx, *latest); err != nil {
			t.Fatal(err)
		}
		// The admin's own change of names and places.
		first.apply(&File{
			Sections:        []string{SectionMenus, SectionBlocks, SectionFrontPage},
			Menus:           []Menu{{Name: "club", Label: "Club", Links: []MenuLink{{Title: "News", View: news.MachineName, Enabled: true}}}},
			Blocks:          []Block{{Name: "contacts", Title: "Contacts", Body: "<p>[[view:" + latest.MachineName + "]]</p>"}},
			BlockPlacements: []BlockPlacement{{Theme: "fixture", Region: "sidebar", View: latest.MachineName, Scope: entity.BlockVisibilityAll}},
			FrontPage:       &FrontPage{View: latest.MachineName},
			// The file tells which Views these are.
			ViewDisplays: first.export().ViewDisplays, Views: first.export().Views,
		})

		// The second site's: others under these names, the same page.
		tags := second.display("Tags", entity.ViewDisplayTypeBlock, "")
		second.display("Cooks", entity.ViewDisplayTypeBlock, "")
		same := second.display("Our news", entity.ViewDisplayTypePage, "news")
		if tags.MachineName != news.MachineName {
			t.Fatalf("%s and %s: the test shows nothing", tags.MachineName, news.MachineName)
		}
		file := first.export()
		plan := second.compare(file)
		if c := change(t, plan, KindDisplay, same.MachineName); c.Status != Changed || !strings.Contains(c.Warnings.String(), `there it is "`+news.MachineName) {
			t.Errorf("the page at the same address: %+v", c)
		}
		if c := change(t, plan, KindDisplay, "latest"); c.Status != Added {
			t.Errorf("a new display: %+v", c)
		}
		second.apply(file)
		if again := second.compare(file); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}

		h, err := second.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got, block := second.byLabel("News"), second.byLabel("Latest")
		if got.ID != same.ID || got.MachineName != same.MachineName {
			t.Errorf("the page is %d %s, want %d %s", got.ID, got.MachineName, same.ID, same.MachineName)
		}
		if got.ViewID == nil || block.ViewID == nil || *got.ViewID != *block.ViewID {
			t.Errorf("the page and the block aren't of one View: %v, %v", got.ViewID, block.ViewID)
		}
		if own := second.byLabel("Tags"); own.ID != tags.ID || own.MachineName != tags.MachineName {
			t.Errorf("the site's own display: %+v", own)
		}
		if l := h.links["club: News"]; l.LinkViewIDValue() != got.ID {
			t.Errorf("the link leads to %d, want %d", l.LinkViewIDValue(), got.ID)
		}
		if p := h.placements["fixture: view latest"]; p.ViewDisplayIDValue() != block.ID {
			t.Errorf("the block's place shows %d, want %d", p.ViewDisplayIDValue(), block.ID)
		}
		if b := h.blocks["contacts"]; b.Body != "<p>[[view:latest]]</p>" {
			t.Errorf("the text that embeds it: %q", b.Body)
		}
		if h.file.FrontPage.View != "latest" {
			t.Errorf("the front page lists %q", h.file.FrontPage.View)
		}
		if s, filters := second.published(got); s.PageSize != 10 || filters != 1 {
			t.Errorf("published: %+v, %d filters", s, filters)
		}

		// A change of what the View's displays follow is published too.
		file = second.export()
		for i := range file.ViewDisplays {
			if d := &file.ViewDisplays[i]; d.Name == "latest" {
				d.Follows, d.ViewConfig = []string{followSettings, followFilters, followSorts, followFields}, ViewConfig{}
			}
		}
		second.apply(file)
		file.Views[0].Settings.PageSize = 33
		file.Views[0].Label = "The news"
		second.apply(file)
		if s, _ := second.published(second.byLabel("Latest")); s.PageSize != 33 {
			t.Errorf("the block that follows its View shows %d, want 33", s.PageSize)
		}
		if s, _ := second.published(second.byLabel("News")); s.PageSize != 10 {
			t.Errorf("the page with its own settings shows %d, want 10", s.PageSize)
		}
		if v := second.export().Views; len(v) != 1 || v[0].Label != "The news" {
			t.Errorf("the View: %+v", v)
		}
	})
}

// TestTransferPlaces - the links and the blocks' places that are there
// change and keep their IDs: others may refer to them.
func TestTransferPlaces(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db, "moderator")
		s.apply(fixture(t))
		before, err := s.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f := fixture(t)
		club := &f.Menus[0]
		// The link to the old site goes to the top, the club's page is named
		// otherwise.
		old := club.Links[0].Links[1]
		club.Links[0].Links = club.Links[0].Links[:1]
		club.Links[1].Title = "Who we are"
		club.Links = append(club.Links, old)
		f.BlockPlacements = slices.DeleteFunc(f.BlockPlacements, func(p BlockPlacement) bool { return p.Block == "club_hidden" })
		for i := range f.BlockPlacements {
			switch p := &f.BlockPlacements[i]; {
			case p.Plugin != "":
				p.Settings = nil
			case p.Block != "":
				p.Region, p.Roles = "footer", nil
			}
		}
		f.Blocks[0].Body = "<p onclick='x()'>At the new mill</p>"
		f.nameThings()
		p := s.apply(f)
		if c := change(t, p, KindMenuLink, "club: Dishes / Old site"); !slices.Equal(c.Differences, []Difference{{"below", `"club: Dishes"`, ""}}) {
			t.Errorf("the link moved to the top: %+v", c.Differences)
		}
		if c := change(t, p, KindPlacement, "fixture: block club_hidden"); c.Status != OnlyHere {
			t.Errorf("a place the file doesn't have: %+v", c)
		}
		if c := change(t, p, KindPlacement, "fixture: block club_contacts"); !strings.Contains(c.Warnings.String(), "anonymous, moderator -> everyone") {
			t.Errorf("who sees the block: %q", c.Warnings)
		}
		if again := s.compare(f); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}
		after, err := s.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for was, now := range map[string]string{
			"club: Dishes": "club: Dishes", "club: Dishes / Sicily": "club: Dishes / Sicily",
			"club: Dishes / Old site": "club: Old site", "club: About the club": "club: Who we are",
		} {
			if a, b := before.links[was].ID, after.links[now].ID; a == 0 || a != b {
				t.Errorf("the link %s: ID %d, was %d", now, b, a)
			}
		}
		for key, was := range before.placements {
			if now := after.placements[key]; now.ID != was.ID {
				t.Errorf("the place %s: ID %d, was %d", key, now.ID, was.ID)
			}
		}
		if got := after.placements["fixture: plugin tag_cloud"].PluginConfig; len(got) > 0 {
			t.Errorf("the tag cloud's settings stay: %v", got)
		}
		if got := after.blocks["club_contacts"].Body; got != "<p>At the new mill</p>" {
			t.Errorf("the block's text: %q", got)
		}
	})
}

// TestTransferSiteRefuses - what of the Views, menus and blocks can't be
// applied, and why.
func TestTransferSiteRefuses(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		settings := func() *ViewSettings {
			return &ViewSettings{Style: entity.ViewDisplayStyleList, Columns: 1, PageSize: 10, Carousel: ViewCarousel{Slides: 1, Effect: "slide"}}
		}
		show := func(name string, typ entity.ViewDisplayType, change func(d *ViewDisplay)) ViewDisplay {
			d := ViewDisplay{Name: name, Label: name, Base: entity.ViewBaseEntityContent, Type: typ, ViewConfig: ViewConfig{Settings: settings()}}
			change(&d)
			return d
		}
		const page, block = entity.ViewDisplayTypePage, entity.ViewDisplayTypeBlock
		s.apply(&File{
			Sections:     []string{SectionVocabularies, SectionViews},
			Vocabularies: []Vocabulary{{Name: "cuisines", Label: "Cuisines", TermPages: true, Terms: []Term{{Slug: "kitchen/italy", Name: "Italy"}}}},
			ViewDisplays: []ViewDisplay{show("here", page, func(d *ViewDisplay) { d.Path = "here" })},
		})
		filter := func(f ViewFilter) func(d *ViewDisplay) {
			return func(d *ViewDisplay) { d.Filters = []ViewFilter{f} }
		}
		f := &File{
			Sections: Sections(),
			Views:    []View{{Name: "talks", Label: "Talks", Base: entity.ViewBaseEntityComment, ViewConfig: ViewConfig{Settings: settings()}}},
			ViewDisplays: []ViewDisplay{
				show("fine", block, func(*ViewDisplay) {}),
				show("at_content", page, func(d *ViewDisplay) { d.Path = "club/about" }),
				show("at_term", page, func(d *ViewDisplay) { d.Path = "kitchen/italy" }),
				show("at_display", page, func(d *ViewDisplay) { d.Path = "here" }),
				show("here", page, func(d *ViewDisplay) { d.Path = "there" }),
				show("no_path", page, func(*ViewDisplay) {}),
				show("bad_tab", entity.ViewDisplayTypeUserTab, func(d *ViewDisplay) { d.TabPath, d.TabAccess = "a b", entity.ViewProfileTabAccessAll }),
				show("same_tab", entity.ViewDisplayTypeUserTab, func(d *ViewDisplay) { d.TabPath, d.TabAccess = "talk", entity.ViewProfileTabAccessAll }),
				show("a_tab", entity.ViewDisplayTypeUserTab, func(d *ViewDisplay) { d.TabPath, d.TabAccess = "talk", entity.ViewProfileTabAccessAll }),
				show("in_talks", block, func(d *ViewDisplay) { d.View = "talks" }),
				show("no_settings", block, func(d *ViewDisplay) { d.Settings = nil }),
				show("no_term", block, filter(ViewFilter{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Terms: []TermRef{{"cuisines", "kitchen/spain"}}})),
				show("no_user", block, filter(ViewFilter{Builtin: "created_by", Operator: entity.ViewFilterOperatorEq, Users: []string{"grace"}})),
				show("no_field", block, filter(ViewFilter{Field: "no_such", Operator: entity.ViewFilterOperatorEq, Value: "1"})),
				show("no_operator", block, filter(ViewFilter{Builtin: "status", Operator: "like", Value: "1"})),
				show("no_choice", block, filter(ViewFilter{Builtin: "status", Operator: entity.ViewFilterOperatorEq, Exposed: "state", FoundOnly: true})),
				show("no_counts", block, filter(ViewFilter{Builtin: "status", Operator: entity.ViewFilterOperatorEq, Exposed: "state", OptionCounts: true})),
				show("no_range", block, filter(ViewFilter{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Exposed: "cuisine", ShowRange: true})),
				show("no_slider", block, filter(ViewFilter{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Exposed: "cuisine", ShowSlider: true})),
				show("no_terms", block, filter(ViewFilter{Builtin: "status", Operator: entity.ViewFilterOperatorEq, Exposed: "state", OptionImage: "cuisine"})),
				show("no_image", block, filter(ViewFilter{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Exposed: "cuisine", OptionImage: "cuisine"})),
				show("style_alone", block, filter(ViewFilter{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Exposed: "cuisine", OptionImageStyle: "card"})),
				show("closes_style", block, func(d *ViewDisplay) { d.Settings.CSS = "</STYLE><script>" }),
				show("terms_attached", entity.ViewDisplayTypeAttachment, func(d *ViewDisplay) { d.Base = entity.ViewBaseEntityTerm }),
				show("terms_by_title", block, func(d *ViewDisplay) {
					d.Base, d.Fields = entity.ViewBaseEntityTerm, []ViewField{{Builtin: "title"}}
				}),
				show("content_by_name", block, func(d *ViewDisplay) { d.Sorts = []ViewSort{{Builtin: "term_name", Direction: "asc"}} }),
				show("no_vocabulary", block, func(d *ViewDisplay) {
					d.Base = entity.ViewBaseEntityTerm
					d.Filters = []ViewFilter{{Builtin: "term_vocabulary", Operator: entity.ViewFilterOperatorIn, Vocabularies: []string{"makers"}}}
				}),
				show("vocabularies_of_status", block, filter(ViewFilter{Builtin: "status", Operator: entity.ViewFilterOperatorEq, Vocabularies: []string{"cuisines"}})),
				show("terms_by_cuisine", block, func(d *ViewDisplay) {
					d.Base, d.Filters = entity.ViewBaseEntityTerm, []ViewFilter{{Field: "cuisine", Operator: entity.ViewFilterOperatorIn, Value: "1"}}
				}),
				show("counts_content", block, func(d *ViewDisplay) { d.Settings.CountTypes = []string{"dish"} }),
				show("counts_nothing", block, func(d *ViewDisplay) {
					d.Base, d.Settings.CountTypes = entity.ViewBaseEntityTerm, []string{"no_such"}
				}),
				show("links_to_block", block, func(d *ViewDisplay) {
					d.Base, d.Settings.LinkView = entity.ViewBaseEntityTerm, "fine"
				}),
			},
			Fields: []Field{{Name: "cuisine", Type: entity.FieldTypeTaxonomy, Settings: map[string]any{"vocabulary": "cuisines"}}},
			ContentTypes: []ContentType{{Name: "dish", Label: "Dish", Publishing: entity.NodePublished, Comments: entity.CommentModeOpen,
				Fields: []TypeField{{Field: "cuisine", Label: "Cuisine"}}}},
			Menus: []Menu{{Name: "club", Label: "Club", Links: []MenuLink{
				{Title: "Gone", Content: "club/gone", Links: []MenuLink{{Title: "Below", URL: "/below"}}},
				{Title: "Number", View: "view_77"},
				{Title: "Block", View: "fine"},
				{Title: "Two", View: "here", URL: "/two"},
				{Title: "Fine", View: "here"},
			}}},
			Blocks: []Block{{Name: "text", Title: "Text", TextFormat: "no_such"}, {Name: "other", Title: "Other", Body: "<p>[[view:fine]] [[view:view_7]] [[block:gone]]</p>"}},
			BlockPlacements: []BlockPlacement{
				{Theme: "fixture", Region: "sidebar", Block: "text", Scope: entity.BlockVisibilityAll},
				{Theme: "fixture", Region: "attic", Block: "other", Scope: entity.BlockVisibilityAll},
				{Theme: "fixture", Region: "footer", Plugin: "weather", Scope: entity.BlockVisibilityAll},
				{Theme: "fixture", Region: "footer", View: "at_display", Scope: entity.BlockVisibilityAll},
				{Theme: "fixture", Region: "footer", Menu: "club", MenuStart: 1, Scope: "some"},
				{Theme: "nowhere", Region: "footer", Menu: "club", MenuStart: 1, Scope: entity.BlockVisibilityAll},
			},
			FrontPage: &FrontPage{View: "closes_style"},
		}
		f.nameThings()
		p, err := s.Apply(context.Background(), f, s.opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []struct {
			kind       Kind
			name, want string
		}{
			{KindDisplay, "at_content", "is taken here: a content item"},
			{KindDisplay, "at_term", "a term of the vocabulary cuisines"},
			{KindDisplay, "at_display", "the view display here has its address"},
			{KindDisplay, "no_path", "a page without a path"},
			{KindDisplay, "bad_tab", `tab_path "a b"`},
			{KindDisplay, "same_tab", `a_tab in the file has the tab "talk"`},
			{KindDisplay, "in_talks", "it lists content, its view comments"},
			{KindView, "talks", "none of its displays can be applied"},
			{KindDisplay, "no_settings", "no settings"},
			{KindDisplay, "no_term", `no term "kitchen/spain"`},
			{KindDisplay, "no_user", `no account "grace"`},
			{KindDisplay, "no_field", `no field "no_such"`},
			{KindDisplay, "no_operator", `"like"`},
			{KindDisplay, "no_choice", "found_only: it offers visitors no choice"},
			{KindDisplay, "no_counts", "option_counts: it offers visitors no choice"},
			{KindDisplay, "no_range", "show_range: it isn't a number filter exposed to visitors"},
			{KindDisplay, "no_slider", `show_slider: it isn't a "from" or "to" number filter exposed to visitors`},
			{KindDisplay, "no_terms", "option_image: it offers visitors no terms"},
			{KindDisplay, "no_image", `option_image: the vocabulary of "cuisine" has no image field "cuisine"`},
			{KindDisplay, "style_alone", "option_image_style: no option_image"},
			{KindDisplay, "closes_style", "closes its <style>"},
			{KindDisplay, "terms_attached", "a View of terms is a page or a block"},
			{KindDisplay, "terms_by_title", "field title: not one of what the View lists (terms)"},
			{KindDisplay, "content_by_name", "sort term_name: not one of what the View lists (content)"},
			{KindDisplay, "no_vocabulary", `filter term_vocabulary: no vocabulary "makers"`},
			{KindDisplay, "vocabularies_of_status", "filter status: vocabularies are term_vocabulary's"},
			{KindDisplay, "terms_by_cuisine", "filter cuisine: not one of what the View lists (terms)"},
			{KindDisplay, "counts_content", "count_types and link_view: a View of terms' settings"},
			{KindDisplay, "counts_nothing", `count_types: no content type "no_such"`},
			{KindDisplay, "links_to_block", `link_view "fine": not a page of content`},
			{KindMenuLink, "club: Gone", `no content at the address "club/gone"`},
			{KindMenuLink, "club: Gone / Below", "the link it is below can't be applied"},
			{KindMenuLink, "club: Number", `which View "view_77" is`},
			{KindMenuLink, "club: Block", "of the type block, not page"},
			{KindMenuLink, "club: Two", "more than one"},
			{KindBlock, "text", `no text format "no_such"`},
			{KindPlacement, "fixture: block text", `no block "text"`},
			{KindPlacement, "fixture: block other", `no region "attic"`},
			{KindPlacement, "fixture: plugin weather", `has the block "weather"`},
			{KindPlacement, "fixture: view at_display", `no view display "at_display"`},
			{KindPlacement, "fixture: menu club", `scope "some"`},
			{KindFrontPage, "view", `no view display "closes_style"`},
		} {
			if c := change(t, p, w.kind, w.name); c.Applied() || !strings.Contains(c.Problems.String(), w.want) {
				t.Errorf("%s %s: the problems %q, want %q", w.kind, w.name, c.Problems, w.want)
			}
		}
		if c := change(t, p, KindBlock, "other"); len(c.Warnings) != 2 || !strings.Contains(c.Warnings[0].Error(), "[[view:view_7]]") || !strings.Contains(c.Warnings[1].Error(), "[[block:gone]]") {
			t.Errorf("what the block's text shows: %q", c.Warnings)
		}
		if !slices.Equal(p.MissingThemes, []string{"nowhere"}) {
			t.Errorf("the themes that aren't here: %q", p.MissingThemes)
		}
		got := s.export()
		var displays []string
		for _, d := range got.ViewDisplays {
			displays = append(displays, d.Name)
		}
		if !slices.Equal(displays, []string{"a_tab", "fine", "here"}) || len(got.Views) != 0 {
			t.Errorf("the Views after: %q, %+v", displays, got.Views)
		}
		if want := []MenuLink{{Title: "Fine", View: "here", key: "club: Fine"}}; !reflect.DeepEqual(got.Menus[0].Links, want) {
			t.Errorf("the links after: %+v", got.Menus[0].Links)
		}
		// Applied once more: the address is free by now.
		if c := change(t, s.compare(f), KindDisplay, "at_display"); !c.Applied() {
			t.Errorf("the display whose address is free: %q", c.Problems)
		}
		// A new block without a place is out of sight.
		if want := []BlockPlacement{{Theme: "default", Region: string(entity.RegionDisabled), Block: "other", Scope: entity.BlockVisibilityAll, key: "default: block other"}}; !reflect.DeepEqual(got.BlockPlacements, want) {
			t.Errorf("the places after: %+v", got.BlockPlacements)
		}
	})
}
