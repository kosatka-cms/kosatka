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
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewdisplaydef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewfilterdef"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestViewFoundFiltersAndTotal - "Show the number of items found" and
// "Offer only options with results" from the admin: both are saved and
// reach the page when the display is published; the page then shows the
// number found with the filters set, offers the streets of the district
// chosen and answers with the filters alone when asked for them.
func TestViewFoundFiltersAndTotal(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSiteWith(t, db, false)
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
		// field - a field of articles by a vocabulary of its own; its ID
		// and its terms'.
		field := func(name, label string, names ...string) (int, map[string]int) {
			t.Helper()
			voc, err := client.TaxonomyVocabulary.Create().SetName(label).SetSlug(name).Save(ctx)
			check(err)
			terms := map[string]int{}
			for _, n := range names {
				term, err := client.TaxonomyTermData.Create().SetVid(voc.ID).SetName(n).SetSlug(name + "/" + strings.ToLower(n)).Save(ctx)
				check(err)
				terms[n] = term.ID
			}
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(entity.FieldTypeTaxonomy)).
				SetConfig(map[string]any{"vocabulary_id": voc.ID}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.FieldInstanceDef.Create().SetContentTypeID(article.ID).SetFieldStorageID(st.ID).SetLabel(label).
				SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			return st.ID, terms
		}
		district, districts := field("district", "District", "Center", "North")
		street, streets := field("street", "Street", "Lake", "Mill", "Pine")
		for title, in := range map[string][2]string{"One": {"Center", "Lake"}, "Two": {"Center", "Mill"}, "Three": {"North", "Pine"}} {
			n, err := client.Node.Create().SetTitle(title).SetType("article").SetStatus(1).SetSlug("article/" + strings.ToLower(title)).
				SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.FieldValueTaxonomy.Create().SetRecordID(n.ID).SetFieldID(district).SetTermID(districts[in[0]]).Exec(ctx))
			check(client.FieldValueTaxonomy.Create().SetRecordID(n.ID).SetFieldID(street).SetTermID(streets[in[1]]).Exec(ctx))
		}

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
		post("", url.Values{"label": {"Flats"}, "display_type": {"page"}, "url_path": {"flats"}, "display_style": {"list"}, "page_size": {"1"}, "status": {"1"},
			"show_pagination": {"1"}, "show_total": {"1"}})
		filter := func(target, value, param, foundOnly string) {
			t.Helper()
			form := url.Values{"target": {target}, "operator": {"eq"}, "value": {value}, "found_only": {foundOnly}}
			if param != "" {
				form.Set("exposed", "1")
				form.Set("exposed_param", param)
			}
			post("/filters", form)
		}
		// One that offers no choice doesn't keep the option.
		filter("builtin:content_type", "article", "", "1")
		filter("field:"+strconv.Itoa(district), "", "district", "")
		filter("field:"+strconv.Itoa(street), "", "street", "1")
		saved, err := client.ViewFilterDef.Query().Where(viewfilterdef.FoundOnly(true)).All(ctx)
		check(err)
		if len(saved) != 1 || saved[0].ExposedParam != "street" {
			t.Fatalf("the filters offering only options with results: %+v", saved)
		}
		shown, err := client.ViewDisplayDef.Query().Where(viewdisplaydef.ID(display.ID)).Only(ctx)
		check(err)
		if !shown.ShowTotal {
			t.Fatal("the number of items isn't saved as shown")
		}
		if _, page := s.get(edit); !strings.Contains(page, "only options with results") || !strings.Contains(page, "Number of items found") {
			t.Error("the display's page doesn't tell of the two settings")
		}
		post("/publish", url.Values{})

		// offered - the streets the page (or the filters alone) offers.
		offered := func(html string) string {
			t.Helper()
			_, list, ok := strings.Cut(html, `data-found-only="street"`)
			if !ok {
				t.Fatalf("no filter by street: %s", html)
			}
			list, _, _ = strings.Cut(list, "</select>")
			var out []string
			for _, name := range []string{"Lake", "Mill", "Pine"} {
				if strings.Contains(list, ">"+name+"<") {
					out = append(out, name)
				}
			}
			return strings.Join(out, " ")
		}
		center := "district=" + strconv.Itoa(districts["Center"])
		for _, c := range []struct{ query, total, streets string }{
			{"", "Found: 3", "Lake Mill Pine"},
			{"?" + center, "Found: 2", "Lake Mill"},
			{"?" + center + "&street=" + strconv.Itoa(streets["Mill"]), "Found: 1", "Lake Mill"},
			{"?" + center + "&street=" + strconv.Itoa(streets["Pine"]), "Found: 0", "Lake Mill Pine"},
		} {
			code, page := s.get("/flats" + c.query)
			if code != http.StatusOK || !strings.Contains(page, c.total) {
				t.Errorf("/flats%s: %d, no %q", c.query, code, c.total)
			}
			if got := offered(page); got != c.streets {
				t.Errorf("/flats%s offers %q, want %q", c.query, got, c.streets)
			}
		}

		resp, err := s.client.Get(s.base + "/flats?" + center + "&_filters=1")
		check(err)
		defer func() { _ = resp.Body.Close() }()
		var form struct{ HTML string }
		check(json.NewDecoder(resp.Body).Decode(&form))
		if resp.Header.Get("Cache-Control") != "no-store" || offered(form.HTML) != "Lake Mill" || strings.Contains(form.HTML, "Found:") {
			t.Errorf("the filters alone (Cache-Control %q): %s", resp.Header.Get("Cache-Control"), form.HTML)
		}
	})
}
