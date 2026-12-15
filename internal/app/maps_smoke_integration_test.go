//go:build dbintegration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestMaps - the maps module on a site: an item's location field shown
// as a map, the content form loading the point picker, the "Map of a
// View" block placed with its settings showing what the list finds for
// the page's filters (labelled by the price as its page shows it), and
// the tile server set on the module's page (a wrong address refused).
func TestMaps(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		ctx := context.Background()
		client := generated.NewClient(generated.Driver(entsql.OpenDB(string(db.Dialect), db.DB)))
		now := time.Now()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		article, err := client.ContentTypeDef.Query().Where(contenttypedef.MachineName("article")).Only(ctx)
		check(err)
		field := func(name, label string, typ entity.ContentTypeFieldType, config map[string]any, formatter string) int {
			t.Helper()
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(typ)).SetConfig(config).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.FieldInstanceDef.Create().SetContentTypeID(article.ID).SetFieldStorageID(st.ID).SetLabel(label).
				SetDetailFormatter(formatter).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			return st.ID
		}
		place := field("place", "Place", entity.FieldTypeLocation, map[string]any{}, "maps_map")
		price := field("price", "Price", entity.FieldTypeNumber, map[string]any{"number_kind": "integer", "suffix": " EUR"}, "")
		for i, f := range []struct {
			title    string
			lat, lng float64
			price    float64
		}{{"Harbour flat", 52.52, 13.405, 250000}, {"Harbour loft", 52.53, 13.41, 410000}, {"Hill house", 48.1, 11.5, 990000}} {
			n, err := client.Node.Create().SetTitle(f.title).SetType("article").SetStatus(1).SetSlug(fmt.Sprintf("article/flat-%d", i)).
				SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.FieldValueLocation.Create().SetRecordID(n.ID).SetFieldID(place).SetLat(f.lat).SetLng(f.lng).SetAddress(f.title + " street").Exec(ctx))
			check(client.FieldValueNumber.Create().SetRecordID(n.ID).SetFieldID(price).SetValue(f.price).Exec(ctx))
		}

		// The item's page: its location on a map, with its address.
		if code, page := s.get("/article/flat-0"); code != http.StatusOK || !strings.Contains(page, `class="maps-map maps-map--field" data-maps data-maps-tiles="https://tile.openstreetmap.org/{z}/{x}/{y}.png"`) ||
			!strings.Contains(page, "/static/modules/maps/maps.min.js") || !strings.Contains(page, "<li>Harbour flat street</li>") {
			t.Errorf("the item's page (%d) has no map:\n%s", code, page)
		}

		// The list: titles containing ?q=, published.
		display, err := client.ViewDisplayDef.Create().SetMachineName("flats").SetLabel("Flats").SetDisplayType(string(entity.ViewDisplayTypePage)).
			SetURLPath("flats").SetBaseEntity(string(entity.ViewBaseEntityContent)).SetDisplayStyle(string(entity.ViewDisplayStyleList)).
			SetPageSize(1).SetStatus(1).SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		check(client.ViewFieldDef.Create().SetViewDisplayID(display.ID).SetLabel("").SetBuiltinField(string(entity.ViewFieldBuiltinTitle)).SetSortOrder(10).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
		s.signIn()
		edit := fmt.Sprintf("/admin/config/views/%d", display.ID)
		token := s.csrf(edit)
		post := func(path string, form url.Values) {
			t.Helper()
			form.Set("csrf_token", token)
			if resp := s.post(edit+path, form); resp.StatusCode >= http.StatusBadRequest || strings.Contains(resp.Header.Get("Location"), "error") {
				t.Fatalf("%s: %d → %q", path, resp.StatusCode, resp.Header.Get("Location"))
			}
		}
		post("/filters", url.Values{"target": {"builtin:status"}, "operator": {"eq"}, "value": {"1"}})
		post("/filters", url.Values{"target": {"builtin:title"}, "operator": {"contains"}, "exposed": {"1"}, "exposed_param": {"q"}})
		post("/publish", url.Values{})

		// The content form loads the picker.
		var nodeID int
		check(db.DB.QueryRow(`SELECT id FROM nodes WHERE slug = 'article/flat-0'`).Scan(&nodeID))
		if _, form := s.get(fmt.Sprintf("/node/%d/edit", nodeID)); !strings.Contains(form, "/static/modules/maps/maps_field.min.js") || !strings.Contains(form, "data-field-locations") {
			t.Error("the content form has no point picker")
		}

		// The block, on the list's page.
		if resp := s.post("/admin/config/blocks/plugin", url.Values{"csrf_token": {s.csrf("/admin/config/blocks")}, "plugin_id": {"view_map"}, "region": {"sidebar"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("place the map: %d", resp.StatusCode)
		}
		var id int
		check(db.DB.QueryRow(`SELECT id FROM block_placements WHERE plugin_id = 'view_map'`).Scan(&id))
		blockEdit := fmt.Sprintf("/admin/config/blocks/plugin/%d/edit", id)
		_, page := s.get(blockEdit)
		for _, want := range []string{`>Flats</option>`, `name="setting_location"`, `>Place (place)</option>`, `>Price (price)</option>`, `name="setting_height"`} {
			if !strings.Contains(page, want) {
				t.Errorf("the placement page has no %s", want)
			}
		}
		save := func(location, height string) string {
			t.Helper()
			resp := s.post(blockEdit, url.Values{"csrf_token": {s.csrf(blockEdit)}, "region": {"sidebar"}, "title": {"On the map"}, "visibility_scope": {"all"},
				"target": {strconv.Itoa(display.ID)}, "setting_location": {location}, "setting_label": {strconv.Itoa(price)}, "setting_height": {height}})
			return resp.Header.Get("Location")
		}
		if where := save(strconv.Itoa(price), "400"); !strings.Contains(where, "error=settings") {
			t.Errorf("a number field saved as the location: %s", where)
		}
		if where := save(strconv.Itoa(place), "400"); strings.Contains(where, "error") {
			t.Fatalf("valid settings refused: %s", where)
		}
		var list string
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if _, list = s.get("/flats?q=Harbour"); strings.Contains(list, "block-view-map") {
				break
			}
		}
		if want := fmt.Sprintf(`data-maps-source="/api/maps/view-map/%d" style="height: 400px"`, id); !strings.Contains(list, want) {
			t.Fatalf("the list's page has no map block (%s):\n%s", want, list)
		}

		// Its markers: what the list finds for the page's filter, all of
		// them, not its page of one.
		visitor := s.visitor()
		code, body := visitor.get(fmt.Sprintf("/api/maps/view-map/%d?q=Harbour", id))
		var got struct {
			Points []struct {
				Lat     float64 `json:"lat"`
				Title   string  `json:"title"`
				URL     string  `json:"url"`
				Label   string  `json:"label"`
				Address string  `json:"address"`
			} `json:"points"`
			Found int  `json:"found"`
			More  bool `json:"more"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatalf("markers: %d %s", code, body)
		}
		labels := map[string]string{}
		for _, p := range got.Points {
			labels[p.Title] = p.Label
		}
		if got.Found != 2 || got.More || len(got.Points) != 2 || labels["Harbour flat"] != "250,000 EUR" || labels["Harbour loft"] != "410,000 EUR" {
			t.Errorf("markers %+v", got)
		}
		if code, _ := visitor.get("/api/maps/view-map/999999"); code != http.StatusNotFound {
			t.Errorf("a block that isn't there: %d", code)
		}

		// The tile server.
		_, settings := s.get("/admin/config/maps")
		if !strings.Contains(settings, `placeholder="https://tile.openstreetmap.org/{z}/{x}/{y}.png"`) {
			t.Fatalf("the settings page:\n%s", settings)
		}
		setTiles := func(tiles string) *http.Response {
			return s.post("/admin/config/maps", url.Values{"csrf_token": {s.csrf("/admin/config/maps")}, "tile_url": {tiles},
				"attribution": {`<a href="https://tiles.example.com">Example tiles</a>`}, "max_zoom": {"18"}, "click_to_load": {"1"}})
		}
		if resp := setTiles("https://tiles.example.com/{z}/{x}.png"); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("an address without {y}: %d", resp.StatusCode)
		}
		if resp := setTiles("https://tiles.example.com/{z}/{x}/{y}.png"); resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "saved=1") {
			t.Fatalf("the tile server not saved: %d %s", resp.StatusCode, resp.Header.Get("Location"))
		}
		code, body = s.get("/api/maps/tiles")
		if code != http.StatusOK || !strings.Contains(body, `"url":"https://tiles.example.com/{z}/{x}/{y}.png"`) || !strings.Contains(body, `"maxZoom":18`) {
			t.Errorf("the tiles for the picker: %d %s", code, body)
		}
		if code, _ := visitor.get("/api/maps/tiles"); code == http.StatusOK {
			t.Error("a visitor got the picker's tiles")
		}
		if _, page := s.get("/article/flat-0"); !strings.Contains(page, `data-maps-tiles="https://tiles.example.com/{z}/{x}/{y}.png"`) || !strings.Contains(page, `data-maps-click="tiles.example.com"`) {
			t.Error("the item's map doesn't follow the settings")
		}
		s.checkLog()
	})
}
