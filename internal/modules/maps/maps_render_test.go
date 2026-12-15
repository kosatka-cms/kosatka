package maps

import (
	"context"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/maps/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// testService - a Service with settings st (as if read), views and
// types.
func testService(st Settings, views modulekit.ViewReader, types modulekit.ContentTypeService) *Service {
	s := NewService(nil, views, types, testkit.Logger())
	s.settings = &st
	return s
}

// TestFieldMap - a location field shown as a map: its points on one map
// (the tiles' settings with it), its places listed under it; nothing
// without a location.
func TestFieldMap(t *testing.T) {
	testkit.UseEngineRoot(t)
	testkit.WithModules(t, map[string]bool{manifest.Name: true})
	st := defaultSettings()
	st.ClickToLoad = true
	f := testService(st, nil, nil).FieldFormatter(testkit.Templates())
	if f.Name != "maps_map" || f.FieldType != modulekit.FieldTypeLocation {
		t.Fatalf("formatter %+v", f)
	}
	out := string(f.Render(context.Background(), []modulekit.Location{{Lat: 59.9386, Lng: 30.3141, Address: "Nevsky 1 & 2"}, {Lat: 1.5, Lng: -2.25}}, modulekit.FieldLayoutAll))
	for _, want := range []string{
		`<!--kosatka:attach maps-->`,
		`class="maps-map maps-map--field" data-maps data-maps-tiles="https://tile.openstreetmap.org/{z}/{x}/{y}.png"`,
		`data-maps-max-zoom="19" data-maps-click="tile.openstreetmap.org"`,
		`data-maps-points="[{&#34;lat&#34;:59.9386,&#34;lng&#34;:30.3141,&#34;address&#34;:&#34;Nevsky 1 \u0026 2&#34;},{&#34;lat&#34;:1.5,&#34;lng&#34;:-2.25}]"`,
		`<li>Nevsky 1 &amp; 2</li><li>1.5, -2.25</li>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
	if strings.Contains(out, "data-maps-source") || strings.Contains(out, "style=") {
		t.Errorf("a field's map with a source or a height: %s", out)
	}
	if out := f.Render(context.Background(), nil, modulekit.FieldLayoutAll); out != "" {
		t.Errorf("no locations: %q", out)
	}
}

// TestViewMapBlock - the View map block: a map asking its placement's
// markers, at its height, loading at once without the click setting.
func TestViewMapBlock(t *testing.T) {
	testkit.UseEngineRoot(t)
	testkit.WithModules(t, map[string]bool{manifest.Name: true})
	s := testService(defaultSettings(), nil, nil)
	p := modulekit.BlockPlacement{ID: 7, PluginConfig: map[string]string{settingHeight: "500"}}
	data, err := s.blockData(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	out := testkit.RenderNamed(t, "block_view_map", map[string]any{"Data": data, "Placement": p}, mapTemplate)
	for _, want := range []string{
		`<div class="block-view-map">`,
		`class="maps-map maps-map--view" data-maps`,
		`data-maps-source="/api/maps/view-map/7" style="height: 500px"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
	if strings.Contains(out, "data-maps-click") || strings.Contains(out, "data-maps-points") {
		t.Errorf("%s", out)
	}
	p.PluginConfig[settingHeight] = "5000"
	if data, _ := s.blockData(context.Background(), p); data.(mapView).Height != defaultHeight {
		t.Errorf("a height out of range: %+v", data)
	}
}

// TestSettingsPage - the settings page: the address typed (empty for the
// default one, which is the placeholder), the attribution, the zoom, the
// click switch; a wrong address marked.
func TestSettingsPage(t *testing.T) {
	testkit.UseEngineRoot(t)
	testkit.WithModules(t, map[string]bool{manifest.Name: true})
	out := testkit.RenderPageContent(t, "admin/maps.html", map[string]any{"settings": defaultSettings(), "defaults": defaultSettings()})
	for _, want := range []string{
		`id="tile_url" name="tile_url" value="" placeholder="https://tile.openstreetmap.org/{z}/{x}/{y}.png"`,
		`id="attribution" name="attribution" value="&amp;copy; &lt;a href=&#34;https://www.openstreetmap.org/copyright&#34;&gt;OpenStreetMap&lt;/a&gt; contributors"`,
		`id="max_zoom" name="max_zoom" value="19"`,
		`id="click_to_load" name="click_to_load" value="1" class="form-check-input">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
	typed := Settings{TileURL: "https://tiles.example.com/{z}/{x}.png", MaxZoom: 18, ClickToLoad: true}
	out = testkit.RenderPageContent(t, "admin/maps.html", map[string]any{"settings": typed, "defaults": defaultSettings(), "error": "placeholders"})
	for _, want := range []string{
		`value="https://tiles.example.com/{z}/{x}.png"`,
		`form-control is-invalid`,
		`The address of the tiles needs {z}, {x} and {y}.`,
		`id="click_to_load" name="click_to_load" value="1" class="form-check-input" checked>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("error: no %s in %s", want, out)
		}
	}
}
