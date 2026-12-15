//go:build dbintegration

package app

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestLocationField - a location field on a site: added to a type and set
// to at most two in the admin, filled in the content form (one that can't
// be read is sent back as typed, nothing saved), shown on the page by its
// addresses, changed and kept by the history, emptied.
func TestLocationField(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := installSite(t, db, nil)
		s.signIn()
		scan := func(to any, query string, args ...any) {
			t.Helper()
			(&sqlRow{t: t, row: db.DB.QueryRow(db.Dialect.Rebind(query), args...)}).scan(to)
		}
		var typeID, fieldID int
		scan(&typeID, "SELECT id FROM content_types WHERE machine_name = ?", "article")
		fields := fmt.Sprintf("/admin/config/content-types/%d/fields", typeID)
		if resp := s.post(fields, url.Values{"csrf_token": {s.csrf(fields)}, "label": {"Offices"}, "machine_name": {"offices"},
			"field_type": {"location"}, "multiple": {"1"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("add the field: %d", resp.StatusCode)
		}
		scan(&fieldID, "SELECT fi.id FROM field_instances fi JOIN field_storages fs ON fs.id = fi.field_storage_id WHERE fs.machine_name = ?", "field_offices")
		settings := fmt.Sprintf("%s/%d", fields, fieldID)
		if _, page := s.get(settings + "/edit"); !strings.Contains(page, `id="max_values"`) {
			t.Errorf("the field's page doesn't ask how many")
		}
		if resp := s.post(settings, url.Values{"csrf_token": {s.csrf(settings + "/edit")}, "label": {"Offices"}, "max_values": {"2"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("the field's settings: %d", resp.StatusCode)
		}
		display := fields + "/display-detail"
		if code, page := s.get(display); code != 200 || !strings.Contains(page, fmt.Sprintf(`name="detail_layout_%d"`, fieldID)) {
			t.Errorf("the display tab (%d) has no choice of the layout", code)
		}
		if resp := s.post(display, url.Values{"csrf_token": {s.csrf(display)}, "order": {fmt.Sprint(fieldID)}, fmt.Sprintf("show_on_detail_%d", fieldID): {"1"},
			fmt.Sprintf("show_label_%d", fieldID): {"1"}, fmt.Sprintf("detail_layout_%d", fieldID): {"all"}}); resp.StatusCode != http.StatusSeeOther || strings.Contains(resp.Header.Get("Location"), "error") {
			t.Fatalf("showing the field: %d, %s", resp.StatusCode, resp.Header.Get("Location"))
		}

		bodyField := regexp.MustCompile(`<textarea[^>]*name="(field_\d+)"`)
		name := fmt.Sprintf("field_%d", fieldID)
		send := func(path string, coordinates, addresses []string) (int, string) {
			t.Helper()
			_, page := s.get(path)
			body := bodyField.FindStringSubmatch(page)
			if body == nil {
				t.Fatalf("no body field on %s", path)
			}
			resp, page := s.postUploadsPage(path, url.Values{"csrf_token": {s.csrf(path)}, "title": {"Our offices"}, body[1]: {"<p>Come in.</p>"}, "status": {"1"},
				name + "_coordinates": coordinates, name + "_address": addresses}, nil)
			return resp.StatusCode, page
		}
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			scan(&n, query, args...)
			return n
		}

		// Sent back as typed.
		for want, sent := range map[string][2][]string{
			"is not a latitude and a longitude": {{"Palace Square", "1, 2"}, {"Arch", ""}},
			"enter the coordinates of":          {{""}, {"Palace Square"}},
			"at most 2 locations":               {{"1, 2", "3, 4", "Palace Square"}, {"", "", ""}},
		} {
			code, page := send("/create/article", sent[0], sent[1])
			if code != http.StatusOK || !strings.Contains(page, want) || !strings.Contains(page, `value="Palace Square"`) {
				t.Errorf("%v: %d, no %q or what was typed", sent, code, want)
			}
		}
		if n := count("SELECT COUNT(*) FROM field_value_location") + count("SELECT COUNT(*) FROM nodes WHERE title = ?", "Our offices"); n != 0 {
			t.Errorf("a refused form saved something: %d", n)
		}

		// Saved; shown by the address, else the coordinates.
		if code, _ := send("/create/article", []string{"59.9386° N, 30.3141° E", "", "-33,8568; 151,2153"}, []string{"Palace Square <1>", "", ""}); code != http.StatusFound {
			t.Fatalf("create: %d", code)
		}
		var id int
		var slug string
		scan(&id, "SELECT id FROM nodes WHERE title = ?", "Our offices")
		scan(&slug, "SELECT slug FROM nodes WHERE title = ?", "Our offices")
		item := fmt.Sprintf("/node/%d", id)
		if code, page := s.get("/" + slug); !strings.Contains(page, `<li class="field-location">Palace Square &lt;1&gt;</li><li class="field-location">-33.8568, 151.2153</li>`) {
			_, shown, _ := strings.Cut(page, "Offices")
			t.Errorf("the page (%d) doesn't show the offices: %.400s", code, shown)
		}
		if _, page := s.get(item + "/edit"); !strings.Contains(page, `value="59.9386, 30.3141"`) || !strings.Contains(page, `value="-33.8568, 151.2153"`) {
			t.Errorf("the edit form doesn't have the saved coordinates")
		}

		// Changed: the history has both states.
		if code, _ := send(item+"/edit", []string{"-33.8568, 151.2153"}, []string{"Bennelong Point"}); code != http.StatusSeeOther {
			t.Fatalf("save: %d", code)
		}
		if n := count("SELECT COUNT(*) FROM field_value_location WHERE record_id = ? AND delta = 0 AND address = ?", id, "Bennelong Point"); n != 1 || count("SELECT COUNT(*) FROM field_value_location") != 1 {
			t.Errorf("the saved locations aren't those sent")
		}
		var first, last int
		(&sqlRow{t: t, row: db.DB.QueryRow(db.Dialect.Rebind("SELECT MIN(id), MAX(id) FROM node_revisions WHERE node_id = ?"), id)}).scan(&first, &last)
		code, page := s.get(fmt.Sprintf("%s/revisions/compare?from=%d&to=%d", item, first, last))
		if code != 200 || !strings.Contains(page, "Palace Square &lt;1&gt; - 59.9386, 30.3141") || !strings.Contains(page, "Bennelong Point - -33.8568, 151.2153") {
			t.Errorf("the history (%d) doesn't show what the offices were", code)
		}

		// Emptied.
		if code, _ := send(item+"/edit", []string{""}, []string{""}); code != http.StatusSeeOther {
			t.Fatalf("empty: %d", code)
		}
		if n := count("SELECT COUNT(*) FROM field_value_location"); n != 0 {
			t.Errorf("%d locations left", n)
		}
		s.checkLog()
	})
}
