package maps

import (
	"context"
	"errors"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// fakeViews - a ViewReader: its displays, what Found finds (and what it
// was asked).
type fakeViews struct {
	displays modulekit.ViewDisplayDefs
	nodes    modulekit.Nodes
	found    int
	err      error

	gotID    int
	gotQuery map[string]string
	gotLimit int
}

func (f *fakeViews) Views(context.Context) (modulekit.ViewDisplayDefs, error) {
	return f.displays, nil
}

func (f *fakeViews) Found(_ context.Context, id int, query map[string]string, limit int) (modulekit.Nodes, int, error) {
	f.gotID, f.gotQuery, f.gotLimit = id, query, limit
	return f.nodes, f.found, f.err
}

// fakeTypes - the catalogue of fields, their names and the nodes' values.
type fakeTypes struct {
	modulekit.ContentTypeService
	storages modulekit.FieldStorageDefs
	labels   map[int]string
	values   map[int]map[int]any
}

func (f fakeTypes) FieldStorages(context.Context) (modulekit.FieldStorageDefs, error) {
	return f.storages, nil
}

func (f fakeTypes) FieldInstanceLabelsByFieldStorageIDs(context.Context, []int) (map[int]string, error) {
	return f.labels, nil
}

func (f fakeTypes) FieldValuesForNodes(_ context.Context, ids []int, _ modulekit.FieldInstanceDefs) (map[int]map[int]any, error) {
	out := map[int]map[int]any{}
	for _, id := range ids {
		out[id] = f.values[id]
	}
	return out, nil
}

// The catalogue of the tests: a location, a price, a note, a picture.
var testCatalogue = fakeTypes{
	storages: modulekit.FieldStorageDefs{
		{ID: 3, MachineName: "field_place", FieldType: modulekit.FieldTypeLocation},
		{ID: 4, MachineName: "field_price", FieldType: modulekit.FieldTypeNumber, Config: map[string]any{"number_kind": "integer", "suffix": " EUR"}},
		{ID: 5, MachineName: "field_note", FieldType: modulekit.FieldTypeText},
		{ID: 6, MachineName: "field_photo", FieldType: modulekit.FieldTypeImage},
	},
	labels: map[int]string{3: "Place", 4: "Price"},
	values: map[int]map[int]any{
		1: {3: []modulekit.Location{{Lat: 52.52, Lng: 13.405, Address: "Main street 1"}}, 4: float64(250000)},
		2: {3: []modulekit.Location{{Lat: 48.1, Lng: 11.5}, {Lat: 48.2, Lng: 11.6, Address: "Second"}}},
		3: {4: float64(99)},
	},
}

// TestViewPoints - the View map's markers: what the block's display finds
// for the page's query, each location a marker with the item's title,
// page and the label field's value as its page shows it; an item without
// a location - none; past the limit - more.
func TestViewPoints(t *testing.T) {
	views := &fakeViews{nodes: modulekit.Nodes{
		{ID: 1, Title: "Flat one", Slug: "flats/one"},
		{ID: 2, Title: "Flat two", Slug: "flats/two"},
		{ID: 3, Title: "No place", Slug: "flats/three"},
	}, found: 1200}
	s := testService(defaultSettings(), views, testCatalogue)
	p := modulekit.BlockPlacement{ID: 7, PluginConfig: map[string]string{modulekit.PluginBlockTargetKey: "12", settingLocation: "3", settingLabel: "4"}}
	points, found, more, err := s.viewPoints(context.Background(), p, map[string]string{"rooms": "2"})
	if err != nil {
		t.Fatal(err)
	}
	if views.gotID != 12 || views.gotQuery["rooms"] != "2" || views.gotLimit != viewMapLimit {
		t.Errorf("asked display %d, query %v, limit %d", views.gotID, views.gotQuery, views.gotLimit)
	}
	want := []point{
		{Lat: 52.52, Lng: 13.405, Title: "Flat one", Address: "Main street 1", URL: "/flats/one", Label: "250,000 EUR"},
		{Lat: 48.1, Lng: 11.5, Title: "Flat two", URL: "/flats/two"},
		{Lat: 48.2, Lng: 11.6, Title: "Flat two", Address: "Second", URL: "/flats/two"},
	}
	if len(points) != len(want) {
		t.Fatalf("points %+v", points)
	}
	for i := range want {
		if points[i] != want[i] {
			t.Errorf("point %d: %+v, want %+v", i, points[i], want[i])
		}
	}
	if found != 1200 || !more {
		t.Errorf("found %d, more %v", found, more)
	}

	// No label: pins.
	p.PluginConfig[settingLabel] = ""
	if points, _, _, _ := s.viewPoints(context.Background(), p, nil); points[0].Label != "" {
		t.Errorf("no label: %+v", points[0])
	}
	// Gone: the location field (or not one), the View.
	for _, cfg := range []map[string]string{
		{modulekit.PluginBlockTargetKey: "12", settingLocation: "4"},
		{modulekit.PluginBlockTargetKey: "12", settingLocation: "99"},
		{settingLocation: "3"},
	} {
		if _, _, _, err := s.viewPoints(context.Background(), modulekit.BlockPlacement{PluginConfig: cfg}, nil); !errors.Is(err, errNoMap) {
			t.Errorf("%v: %v, want errNoMap", cfg, err)
		}
	}
	views.err = modulekit.ErrEntityNotFound
	if _, _, _, err := s.viewPoints(context.Background(), modulekit.BlockPlacement{PluginConfig: map[string]string{modulekit.PluginBlockTargetKey: "12", settingLocation: "3"}}, nil); !modulekit.IsNotFound(err) {
		t.Errorf("a display not shown: %v", err)
	}
}

// TestBlockChoices - the block's choices: the content Views' displays
// (named with their View, not a Default, not a comment View's), the
// location fields, the label fields that read as a word (none - a pin).
func TestBlockChoices(t *testing.T) {
	view := 1
	views := &fakeViews{displays: modulekit.ViewDisplayDefs{
		{ID: 10, ViewID: &view, IsDefault: true, Label: "Flats"},
		{ID: 11, ViewID: &view, Label: "Page"},
		{ID: 12, Label: "Houses"},
		{ID: 13, Label: "Comments", BaseEntity: "comment"},
	}}
	s := testService(defaultSettings(), views, testCatalogue)
	targets, err := s.blockTargets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0] != (modulekit.PluginBlockTarget{Value: "11", Label: "Flats: Page"}) || targets[1] != (modulekit.PluginBlockTarget{Value: "12", Label: "Houses"}) {
		t.Errorf("targets %+v", targets)
	}
	settings, err := s.blockSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(settings) != 3 {
		t.Fatalf("settings %+v", settings)
	}
	if l := settings[0]; l.Key != settingLocation || l.Default != "3" || len(l.Options) != 1 || l.Options[0].Label != "Place (field_place)" {
		t.Errorf("location %+v", l)
	}
	if l := settings[1]; l.Key != settingLabel || len(l.Options) != 3 || l.Options[0].Value != "" || l.Options[1].Label != "Price (field_price)" || l.Options[2].Label != "field_note" {
		t.Errorf("label %+v", l)
	}
	if h := settings[2]; h.Key != settingHeight || h.Default != "420" || h.Min != minHeight || h.Max != maxHeight {
		t.Errorf("height %+v", h)
	}
}
