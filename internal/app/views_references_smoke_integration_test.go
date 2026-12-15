//go:build dbintegration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestViewReferences - a reference field in a View's list: links to the
// published content it names, on the View's page, its next page loaded in
// place, the admin's preview and a cached block with its pages; the block
// follows the content named - renamed, unpublished, of a type closed to
// guests - by itself.
func TestViewReferences(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		s.signIn()
		ctx := context.Background()
		client := generated.NewClient(generated.Driver(entsql.OpenDB(string(db.Dialect), db.DB)))
		now := time.Now()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}

		// Articles name pages: several, a draft alone, one.
		article, err := client.ContentTypeDef.Query().Where(contenttypedef.MachineName("article")).Only(ctx)
		check(err)
		venue, err := client.FieldStorageDef.Create().SetMachineName("venue").SetFieldType(string(entity.FieldTypeReference)).
			SetConfig(map[string]any{"multiple": true}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		check(err)
		check(client.FieldInstanceDef.Create().SetContentTypeID(article.ID).SetFieldStorageID(venue.ID).SetLabel("Venue").
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
		created := now.Add(-time.Hour)
		node := func(typ, title string, status int, venues ...int) int {
			t.Helper()
			created = created.Add(time.Minute)
			n, err := client.Node.Create().SetTitle(title).SetType(typ).SetStatus(status).SetSlug(strings.ReplaceAll(strings.ToLower(title), " ", "-")).
				SetCreatedBy(1).SetCreatedAt(created).SetUpdatedAt(created).Save(ctx)
			check(err)
			for delta, id := range venues {
				check(client.FieldValueReferenceMulti.Create().SetRecordID(n.ID).SetFieldID(venue.ID).SetTargetNodeID(id).SetDelta(delta).Exec(ctx))
			}
			return n.ID
		}
		main, small, draft := node("page", "Main hall", 1), node("page", "Small hall", 1), node("page", "Draft hall", 0)
		node("article", "Act one", 1, small, draft, main)
		node("article", "Act two", 1, draft)
		node("article", "Act three", 1, main)

		// A View's page and a block, two items and one a page.
		display := func(name string, typ entity.ViewDisplayType, pageSize int) int {
			t.Helper()
			d, err := client.ViewDisplayDef.Create().SetMachineName(name).SetLabel(name).SetDisplayType(string(typ)).
				SetURLPath(map[bool]string{true: name}[typ == entity.ViewDisplayTypePage]).SetBaseEntity(string(entity.ViewBaseEntityContent)).
				SetDisplayStyle(string(entity.ViewDisplayStyleList)).SetPageSize(pageSize).SetShowPagination(true).SetPaginationAjax(true).
				SetStatus(1).SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			check(err)
			check(client.ViewFieldDef.Create().SetViewDisplayID(d.ID).SetLabel("").SetBuiltinField(string(entity.ViewFieldBuiltinTitle)).SetSortOrder(10).
				SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			check(client.ViewFieldDef.Create().SetViewDisplayID(d.ID).SetLabel("").SetFieldStorageID(venue.ID).SetShowLabel(true).SetSortOrder(20).
				SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			check(client.ViewFilterDef.Create().SetViewDisplayID(d.ID).SetBuiltinField(string(entity.ViewFilterBuiltinContentType)).SetOperator(string(entity.ViewFilterOperatorEq)).
				SetValue("article").SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			check(client.ViewSortDef.Create().SetViewDisplayID(d.ID).SetBuiltinField(string(entity.ViewSortBuiltinCreatedAt)).SetDirection("asc").
				SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx))
			return d.ID
		}
		page, block := display("program", entity.ViewDisplayTypePage, 2), display("acts", entity.ViewDisplayTypeBlock, 1)
		if resp := s.post("/admin/config/blocks/view", url.Values{"csrf_token": {s.csrf("/admin/config/blocks")}, "view_display_id": {fmt.Sprint(block)},
			"region": {"sidebar"}, "visibility_scope": {"all"}}); resp.StatusCode != http.StatusSeeOther || strings.Contains(resp.Header.Get("Location"), "error") {
			t.Fatalf("place the View block: %d %s", resp.StatusCode, resp.Header.Get("Location"))
		}
		var placement int
		check(db.DB.QueryRow(db.Dialect.Rebind(`SELECT id FROM block_placements WHERE view_display_id = ?`), block).Scan(&placement))

		guest := s.visitor()
		// call - the "html" of a JSON answer.
		call := func(as *site, method, path, body string) string {
			t.Helper()
			req, err := http.NewRequestWithContext(ctx, method, s.base+path, strings.NewReader(body))
			check(err)
			req.Header.Set("X-Requested-With", "XMLHttpRequest")
			if method == http.MethodPost {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-CSRF-Token", as.csrf("/admin/config/views"))
			}
			resp, err := as.client.Do(req)
			check(err)
			defer func() { _ = resp.Body.Close() }()
			var out struct{ HTML string }
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("%s %s: %d %v", method, path, resp.StatusCode, err)
			}
			return out.HTML
		}
		// venues - what the list in html shows of the field, a row each.
		venueField := regexp.MustCompile(`(?s)item-field-name-venue">(.*?)</div>`)
		venues := func(html string) string {
			var rows []string
			for _, m := range venueField.FindAllStringSubmatch(html, -1) {
				rows = append(rows, strings.Join(strings.Fields(m[1]), " "))
			}
			return strings.Join(rows, "; ")
		}
		row := func(links ...string) string {
			return `<span class="item-field-label">Venue:</span> <span class="item-field-value">` + strings.Join(links, ", ") + `</span>`
		}
		const mainLink, smallLink = `<a href="/main-hall">Main hall</a>`, `<a href="/small-hall">Small hall</a>`
		both := row(smallLink, mainLink)

		// The second article's is a draft: nothing, its label neither.
		if _, html := guest.get("/program"); venues(html) != both {
			t.Errorf("the View's page: %s", venues(html))
		}
		if got := venues(call(guest, http.MethodGet, "/program?page=2", "")); got != row(mainLink) {
			t.Errorf("the page loaded in place: %s", got)
		}
		if got := venues(call(s, http.MethodPost, fmt.Sprintf("/admin/config/views/%d/preview", page), `{"display_style": "list", "page_size": 5}`)); got != both+"; "+row(mainLink) {
			t.Errorf("the preview: %s", got)
		}

		// The block: cached for everyone, its other pages not.
		inBlock := func(as *site) string {
			t.Helper()
			_, html := as.get("/comments/recent")
			if !strings.Contains(html, "Act one") {
				return "no block"
			}
			return venues(html)
		}
		waitFor := func(what, want string) {
			t.Helper()
			for deadline := time.Now().Add(15 * time.Second); inBlock(guest) != want && time.Now().Before(deadline); {
				time.Sleep(200 * time.Millisecond)
			}
			if got := inBlock(guest); got != want {
				t.Errorf("the block, %s: %s, want %s", what, got, want)
			}
		}
		waitFor("placed", both)
		blockPage := func(n int) string {
			t.Helper()
			return venues(call(guest, http.MethodGet, fmt.Sprintf("/api/view-block/%d?page=%d", placement, n), ""))
		}
		if two, three := blockPage(2), blockPage(3); two != "" || three != row(mainLink) {
			t.Errorf("the block's pages: 2 - %q, 3 - %q", two, three)
		}

		save := func(id int, v url.Values) {
			t.Helper()
			edit := fmt.Sprintf("/node/%d/edit", id)
			v.Set("csrf_token", s.csrf(edit))
			if resp := s.postMultipart(edit, v); resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("save %s: %d", edit, resp.StatusCode)
			}
		}
		save(main, url.Values{"title": {"Grand & Old"}, "status": {"1"}})
		var slug string
		check(db.DB.QueryRow(db.Dialect.Rebind(`SELECT slug FROM nodes WHERE id = ?`), main).Scan(&slug))
		renamed := `<a href="/` + slug + `">Grand &amp; Old</a>`
		waitFor("a venue renamed", row(smallLink, renamed))
		save(small, url.Values{"title": {"Small hall"}, "status": {"0"}})
		waitFor("a venue unpublished", row(renamed))

		// Pages for signed-in users only: gone for a guest, there for others.
		var typeID int
		check(db.DB.QueryRow(`SELECT id FROM content_types WHERE machine_name = 'page'`).Scan(&typeID))
		if _, ok := s.submit(fmt.Sprintf("/admin/config/content-types/%d", typeID), "", url.Values{"view_roles": {entity.RoleUser}}); !ok {
			t.Fatal("close the type")
		}
		waitFor("the venues' type closed", "")
		if _, html := guest.get("/program"); venues(html) != "" {
			t.Errorf("a guest sees the closed venues: %s", venues(html))
		}
		if got := blockPage(3); got != "" {
			t.Errorf("a guest sees the closed venues in the block's page: %s", got)
		}
		if got := inBlock(s); got != row(renamed) {
			t.Errorf("who may view them sees %s", got)
		}
		if got := inBlock(guest); got != "" {
			t.Errorf("a guest sees them after who may: %s", got)
		}
		s.checkLog()
	})
}
