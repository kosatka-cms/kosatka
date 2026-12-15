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
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewdisplaydef"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestViewEachDate - "Show an item at each of its dates" from the admin:
// the settings form offers the date fields with several dates, a page
// lists an item once per date, under each day's heading, after the
// display is published, the site's RSS has the item once; the field is
// in use by the Views.
func TestViewEachDate(t *testing.T) {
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
		field := func(name, label string, multiple bool) int {
			t.Helper()
			st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(entity.FieldTypeDate)).
				SetConfig(map[string]any{"multiple": multiple}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.FieldInstanceDef.Create().SetContentTypeID(article.ID).SetFieldStorageID(st.ID).SetLabel(label).
				SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			return st.ID
		}
		shows, single := field("show_dates", "Shows", true), field("premiere", "Premiere", false)

		node := func(title string, dates ...string) {
			t.Helper()
			n, err := client.Node.Create().SetTitle(title).SetType("article").SetStatus(1).SetPromote(true).SetSlug("article/" + strings.ToLower(title)).
				SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			for delta, d := range dates {
				day, err := time.Parse(time.DateOnly, d)
				check(err)
				check(client.FieldValueDate.Create().SetRecordID(n.ID).SetFieldID(shows).SetValue(day).SetDelta(delta).Exec(ctx))
			}
		}
		node("Hamlet", "2031-05-02", "2031-05-07")
		node("Faust", "2031-05-02")

		display, err := client.ViewDisplayDef.Create().SetMachineName("program").SetLabel("Program").SetDisplayType(string(entity.ViewDisplayTypePage)).
			SetURLPath("program").SetBaseEntity(string(entity.ViewBaseEntityContent)).SetDisplayStyle(string(entity.ViewDisplayStyleList)).
			SetPageSize(10).SetStatus(1).SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		check(client.ViewFieldDef.Create().SetViewDisplayID(display.ID).SetLabel("").SetBuiltinField(string(entity.ViewFieldBuiltinTitle)).SetSortOrder(10).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
		check(client.ViewFieldDef.Create().SetViewDisplayID(display.ID).SetLabel("").SetFieldStorageID(shows).SetSortOrder(20).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
		check(client.ViewSortDef.Create().SetViewDisplayID(display.ID).SetFieldStorageID(shows).SetDirection("asc").
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))

		s.signIn()
		edit := fmt.Sprintf("/admin/config/views/%d", display.ID)
		option := func(id int) string { return `<option value="` + strconv.Itoa(id) + `">` }
		_, page := s.get(edit)
		_, page, _ = strings.Cut(page, `id="settings-each-date-field"`)
		page, _, _ = strings.Cut(page, "</select>")
		if !strings.Contains(page, option(shows)+"Shows (show_dates)") || strings.Contains(page, option(single)) {
			t.Errorf("the fields offered: %s", page)
		}

		form := url.Values{"csrf_token": {s.csrf(edit)}, "label": {"Program"}, "display_type": {"page"}, "url_path": {"program"},
			"display_style": {"list"}, "page_size": {"10"}, "status": {"1"}, "group_by_field": {"show_dates"}, "group_date_format": {"day"},
			"each_date_field_storage_id": {strconv.Itoa(shows)}}
		// Each item once, as before the setting.
		if code, program := s.get("/program"); code != http.StatusOK || strings.Count(program, "Hamlet") == 0 {
			t.Fatalf("the program: %d", code)
		}
		if resp := s.post(edit, form); resp.StatusCode >= http.StatusBadRequest || strings.Contains(resp.Header.Get("Location"), "error") {
			t.Fatalf("saving the settings: %d → %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		saved, err := client.ViewDisplayDef.Query().Where(viewdisplaydef.ID(display.ID)).Only(ctx)
		check(err)
		if saved.EachDateFieldStorageID == nil || *saved.EachDateFieldStorageID != shows {
			t.Fatalf("saved: %v, want %d", saved.EachDateFieldStorageID, shows)
		}
		if resp := s.post(edit+"/publish", url.Values{"csrf_token": {s.csrf(edit)}}); resp.StatusCode >= http.StatusBadRequest {
			t.Fatalf("publishing: %d", resp.StatusCode)
		}
		_, program := s.get("/program")
		_, list, _ := strings.Cut(program, `id="view-list-container"`)
		first, second, ok := strings.Cut(list, "07.05.2031")
		if !ok || strings.Count(list, "02.05.2031") == 0 {
			t.Fatalf("the days' headings: %s", list)
		}
		if !strings.Contains(first, "Hamlet") || !strings.Contains(first, "Faust") || !strings.Contains(second, "Hamlet") || strings.Contains(second, "Faust") {
			t.Errorf("the 2nd: %s\nthe 7th: %s", first, second)
		}

		// The preview: the draft's "no" - each item once.
		preview := func(each int) int {
			t.Helper()
			body, err := json.Marshal(map[string]any{"display_style": "list", "page_size": 10, "each_date_field_storage_id": each})
			check(err)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+edit+"/preview", strings.NewReader(string(body)))
			check(err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", s.csrf(edit))
			resp, err := s.client.Do(req)
			check(err)
			defer func() { _ = resp.Body.Close() }()
			var out struct{ HTML string }
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("the preview: %d %v", resp.StatusCode, err)
			}
			return strings.Count(out.HTML, ">Hamlet<")
		}
		if once, twice := preview(0), preview(shows); once == 0 || twice != 2*once {
			t.Errorf("the preview: %d times without the setting, %d with it", once, twice)
		}

		// The site's RSS of such a View has each item once.
		front, err := client.ViewDisplayDef.Query().Where(viewdisplaydef.MachineName("frontpage")).Only(ctx)
		check(err)
		check(client.ViewDisplayDef.UpdateOneID(front.ID).SetEachDateFieldStorageID(shows).Exec(ctx))
		frontEdit := fmt.Sprintf("/admin/config/views/%d", front.ID)
		if resp := s.post(frontEdit+"/publish", url.Values{"csrf_token": {s.csrf(frontEdit)}}); resp.StatusCode >= http.StatusBadRequest {
			t.Fatalf("publishing the front page: %d", resp.StatusCode)
		}
		if _, feed := s.get("/rss.xml"); strings.Count(feed, "<title>Hamlet</title>") != 1 || strings.Count(feed, "<title>Faust</title>") != 1 {
			t.Errorf("the RSS: %s", feed)
		}

		// The field is in use by the View's field, sort and setting, and the
		// front page's setting.
		if u, err := database.NewContentTypeRepository(client).FieldStorageUsage(ctx, shows); err != nil || u.Views != 4 || u.Removable() {
			t.Errorf("the field's usage: %+v %v, want 4 of Views", u, err)
		}
	})
}
