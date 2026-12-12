package transfer

import (
	"maps"
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestAlignDisplays - the file's displays are found here by name, address
// or label; a name the engine gave says nothing by itself, and isn't
// brought.
func TestAlignDisplays(t *testing.T) {
	const page, block = entity.ViewDisplayTypePage, entity.ViewDisplayTypeBlock
	for _, c := range []struct {
		name       string
		here, file []ViewDisplay
		want       map[string]string
	}{
		{"the same name", []ViewDisplay{{Name: "news", Label: "News"}}, []ViewDisplay{{Name: "news", Label: "All the news"}}, nil},
		{"one name the engine gave, two displays",
			[]ViewDisplay{{Name: "view_3", Label: "News", Type: block}}, []ViewDisplay{{Name: "view_3", Label: "Tags", Type: block}},
			map[string]string{"view_3": "tags"}},
		{"one name the engine gave and one label", []ViewDisplay{{Name: "view_3", Label: "News"}}, []ViewDisplay{{Name: "view_3", Label: "News"}}, nil},
		{"by the address",
			[]ViewDisplay{{Name: "view_3", Label: "News", Type: page, Path: "news"}}, []ViewDisplay{{Name: "all_news", Label: "All", Type: page, Path: "news"}},
			map[string]string{"all_news": "view_3"}},
		{"by the label and type",
			[]ViewDisplay{{Name: "view_3", Label: "News", Type: page, Path: "a"}, {Name: "view_4", Label: "News", Type: block}},
			[]ViewDisplay{{Name: "view_7", Label: "News", Type: block}},
			map[string]string{"view_7": "view_4"}},
		{"two labelled so",
			[]ViewDisplay{{Name: "view_3", Label: "News", Type: block}, {Name: "view_4", Label: "News", Type: block}},
			[]ViewDisplay{{Name: "view_7", Label: "News", Type: block}},
			map[string]string{"view_7": "news"}},
		{"both named", []ViewDisplay{{Name: "news", Label: "News"}}, []ViewDisplay{{Name: "latest", Label: "News"}}, nil},
		{"the name of the label is taken",
			[]ViewDisplay{{Name: "news", Label: "Other"}}, []ViewDisplay{{Name: "view_7", Label: "News"}},
			map[string]string{"view_7": "news_2"}},
		{"names changed places",
			[]ViewDisplay{{Name: "view_1", Label: "A"}, {Name: "view_2", Label: "B"}}, []ViewDisplay{{Name: "view_1", Label: "B"}, {Name: "view_2", Label: "A"}},
			map[string]string{"view_1": "view_2", "view_2": "view_1"}},
	} {
		if got := alignDisplays(c.here, c.file); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRenameDisplays - a display's new name goes wherever the file has the
// old one.
func TestRenameDisplays(t *testing.T) {
	const text, renamed = `<p>[[view:view_1]] [[block:view_1]]</p>`, `<p>[[view:news]] [[block:view_1]]</p>`
	f := &File{
		Views:           []View{{Name: "view_1", ViewConfig: ViewConfig{Settings: &ViewSettings{Header: text}}}},
		ViewDisplays:    []ViewDisplay{{Name: "view_1", ViewConfig: ViewConfig{Settings: &ViewSettings{Footer: text}}}},
		Menus:           []Menu{{Name: "main", Links: []MenuLink{{Title: "A", URL: "/"}, {Title: "B", URL: "/b", Links: []MenuLink{{Title: "News", View: "view_1"}}}}}},
		Blocks:          []Block{{Name: "view_1", Body: text}},
		BlockPlacements: []BlockPlacement{{Theme: "x", View: "view_1"}, {Theme: "x", Menu: "view_1"}},
		FrontPage:       &FrontPage{View: "view_1"},
	}
	f.renameDisplays(map[string]string{"view_1": "news"})
	for what, got := range map[string][2]string{
		"a View's header":      {f.Views[0].Settings.Header, renamed},
		"a View":               {f.Views[0].Name, "view_1"},
		"a display":            {f.ViewDisplays[0].Name, "news"},
		"a display's footer":   {f.ViewDisplays[0].Settings.Footer, renamed},
		"a link":               {f.Menus[0].Links[1].Links[0].View, "news"},
		"a block":              {f.Blocks[0].Name, "view_1"},
		"a block's text":       {f.Blocks[0].Body, renamed},
		"a placement":          {f.BlockPlacements[0].View, "news"},
		"a placement's name":   {f.BlockPlacements[0].key, "x: view news"},
		"a menu's placement":   {f.BlockPlacements[1].Menu, "view_1"},
		"the front page's one": {f.FrontPage.View, "news"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %q, want %q", what, got[0], got[1])
		}
	}
}

// TestAlignViews - a View of several displays is the one its displays are
// in here, else the only one labelled so; a new one is named by its label.
func TestAlignViews(t *testing.T) {
	here := &File{
		Views:        []View{{Name: "view_1", Label: "News"}, {Name: "view_2", Label: "Tags"}, {Name: "view_3", Label: "Cooks"}},
		ViewDisplays: []ViewDisplay{{Name: "news", View: "view_1"}, {Name: "cooks", View: "view_3"}},
	}
	file := &File{
		Views: []View{{Name: "view_2", Label: "All the news"}, {Name: "view_1", Label: "Tags"}, {Name: "view_9", Label: "Dishes"}},
		ViewDisplays: []ViewDisplay{{Name: "news", View: "view_2"}, {Name: "tags", View: "view_1"}, {Name: "dishes", View: "view_9"},
			{Name: "cooks"}, {Name: "alone"}},
	}
	alignViews(here, file)
	var groups, displays []string
	for _, v := range file.Views {
		groups = append(groups, v.Name)
	}
	for _, d := range file.ViewDisplays {
		displays = append(displays, d.View)
	}
	if want := []string{"view_1", "view_2", "dishes"}; !slices.Equal(groups, want) {
		t.Errorf("the Views %q, want %q", groups, want)
	}
	if want := []string{"view_1", "view_2", "dishes", "view_3", ""}; !slices.Equal(displays, want) {
		t.Errorf("the displays' Views %q, want %q", displays, want)
	}
}
