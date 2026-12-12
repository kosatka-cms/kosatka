//go:build dbintegration

package app

import (
	"bytes"
	"html"
	"image"
	_ "image/jpeg"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/internal/transfer"
)

// TestSettingsPage moves settings through the admin, as the browser does:
// not a guest's; the site's settings downloaded; changed and uploaded - the
// comparison tells what would change, and changes nothing; applied - the
// site works with them without a restart: the menu, the date format, the
// pictures in the image style, the pages' titles; the roles only when
// chosen; the settings as they were bring them back. A page of another file,
// or of the site as it was, applies nothing.
func TestSettingsPage(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSiteWith(t, db, true)
		const page = settingsrun.PagePath
		for _, path := range []string{"", "/export?section=roles", "/compare", "/result", "/status", "/before"} {
			if code, _ := s.get(page + path); code == http.StatusOK {
				t.Errorf("a guest sees %s", path)
			}
		}
		member := s.visitor()
		s.signIn()
		csrf := s.csrf(page)
		post := func(path string, form url.Values) (int, string, string) {
			t.Helper()
			form.Set("csrf_token", csrf)
			return s.postRead(page+path, form)
		}
		upload := func(f []byte) (int, string) {
			t.Helper()
			resp, body := s.postUploadsPage(page+"/file", url.Values{"csrf_token": {csrf}}, []upload{{"file", "other site.yaml", string(f)}})
			return resp.StatusCode, body
		}
		has := func(body string, wants ...string) {
			t.Helper()
			body = html.UnescapeString(strings.Join(strings.Fields(body), " "))
			for _, want := range wants {
				if !strings.Contains(body, want) {
					t.Errorf("the page has no %q:\n%s", want, body)
				}
			}
		}
		hidden := func(body, name string) string {
			t.Helper()
			m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("no field %s in:\n%s", name, body)
			}
			return m[1]
		}
		// follow - the page a redirect leads to, if the one at path does.
		follow := func(path string) string {
			t.Helper()
			resp, err := s.client.Get(s.base + path)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if where := resp.Header.Get("Location"); where != "" {
				path = where
			}
			_, body := s.get(path)
			return body
		}
		// apply applies the sections as the comparison shown tells; the
		// result's page.
		apply := func(comparison string, sections ...string) string {
			t.Helper()
			code, where, body := post("/apply", url.Values{"id": {hidden(comparison, "id")}, "fingerprint": {hidden(comparison, "fingerprint")}, "chosen": {"1"}, "section": sections})
			if code != http.StatusSeeOther || !strings.HasSuffix(where, page+"/result") {
				t.Fatalf("applying: %d → %q\n%s", code, where, body)
			}
			for range 600 {
				if _, status := s.get(page + "/status"); strings.Contains(status, `"running":false`) {
					return follow(page + "/result")
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("applying didn't end")
			return ""
		}
		export := func(query string) *transfer.File {
			t.Helper()
			code, data := s.get(page + "/export?" + query)
			if code != http.StatusOK {
				t.Fatalf("the export %s: %d", query, code)
			}
			f, err := transfer.Parse([]byte(data))
			if err != nil {
				t.Fatalf("%v\n%s", err, data)
			}
			return f
		}

		_, body := s.get(page)
		has(body, "Download this site's settings", `name="section" value="roles" checked>`, `name="vocabulary" value="`)
		if code, body := s.get(page + "/export"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Choose at least one section.") {
			t.Errorf("an export of nothing: %d", code)
		}
		if f := export("section=menus&section=roles&terms=none"); !slices.Equal(f.Sections, []string{transfer.SectionRoles, transfer.SectionMenus}) || f.ContentTypes != nil {
			t.Errorf("the sections chosen: %v", f.Sections)
		}
		all := "chosen=1"
		for _, section := range transfer.Sections() {
			all += "&section=" + section
		}
		f := export(all + "&terms=all")
		if terms := func(f *transfer.File) (n int) {
			for _, v := range f.Vocabularies {
				n += len(v.Terms)
			}
			return n
		}; terms(f) == 0 || terms(export(all+"&terms=none")) != 0 || terms(export(all+"&terms=chosen&vocabulary="+f.Vocabularies[0].Name)) != len(f.Vocabularies[0].Terms) {
			t.Error("the terms aren't those chosen")
		}

		// Another site's settings: this one's, changed.
		for i := range f.DateFormats {
			f.DateFormats[i].Pattern = `\o\n Y/m/d`
		}
		for i := range f.ImageStyles {
			if st := &f.ImageStyles[i]; st.Name == "article_card" {
				st.Width, st.Height = 200, 100
			}
		}
		for i := range f.Menus {
			if f.Menus[i].Name == "main" {
				f.Menus[i].Links = append(f.Menus[i].Links, transfer.MenuLink{Title: "Moved here", URL: "/moved", Enabled: true, Weight: 50},
					transfer.MenuLink{Title: "To nowhere", Content: "no/such/page", Enabled: true, Weight: 51})
			}
		}
		f.SEOTemplates = append(slices.DeleteFunc(f.SEOTemplates, func(s transfer.SEOTemplate) bool { return s.Pages == "content" && s.ContentType == "article" }),
			transfer.SEOTemplate{Pages: "content", ContentType: "article", Title: "[node:title] - moved"})
		for i := range f.Roles {
			if f.Roles[i].Name == entity.RoleUser {
				f.Roles[i].Permissions = append(f.Roles[i].Permissions, "create article content")
			}
		}
		var file bytes.Buffer
		if err := f.Write(&file); err != nil {
			t.Fatal(err)
		}

		if code, body := upload([]byte("<html></html>")); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Not a file of a Kosatka site") {
			t.Errorf("a file of something else: %d", code)
		}
		if code, _ := upload(file.Bytes()); code != http.StatusSeeOther {
			t.Fatalf("the upload: %d", code)
		}
		front := func() (body, picture, article string) {
			t.Helper()
			_, body = s.visitor().get("/")
			m := regexp.MustCompile(`<a href="(/[^"]+)"[^>]*>\s*<img src="(/uploads/styles/article_card/[^"]+)"`).FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("no article's picture on the front page:\n%s", body)
			}
			return body, m[2], m[1]
		}
		width := func(picture string) int {
			t.Helper()
			code, data := s.get(picture)
			pic, _, err := image.DecodeConfig(strings.NewReader(data))
			if err != nil {
				t.Fatalf("%s: %d, %v", picture, code, err)
			}
			return pic.Width
		}
		was, picture, article := front()
		if n := width(picture); n != 720 {
			t.Fatalf("the picture's width %d", n)
		}

		_, comparison := s.get(page + "/compare")
		has(comparison, "other site.yaml", "Links - new: 1, can't be applied: 1", "To nowhere", "Can't be applied: 1", `No content at the address "no/such/page"`, "Not taken unless you say so.",
			`<code>width</code> <del>720</del> <span aria-hidden="true">→</span> <ins>200</ins>`)
		if now, _, _ := front(); now != was {
			t.Error("the comparison changed the site")
		}
		// Nothing is applied yet: the result's page is the comparison.
		has(follow(page+"/result"), "other site.yaml", "Can't be applied: 1", "Links - new: 1")

		// What isn't the comparison shown isn't applied.
		if code, _, body := post("/apply", url.Values{"id": {"another"}, "fingerprint": {hidden(comparison, "fingerprint")}, "chosen": {"1"}, "section": {"menus"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Another file has been uploaded") {
			t.Errorf("another file's page: %d", code)
		}
		if code, _, body := post("/apply", url.Values{"id": {hidden(comparison, "id")}, "fingerprint": {hidden(comparison, "fingerprint")}, "chosen": {"1"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "There is nothing to apply") {
			t.Errorf("nothing chosen: %d", code)
		}
		_, menus := s.get(page + "/compare?chosen=1&section=menus")
		if _, err := db.DB.Exec(`UPDATE date_formats SET pattern = 'Y' WHERE machine_name = 'medium'`); err != nil {
			t.Fatal(err)
		}
		rest := slices.DeleteFunc(transfer.Sections(), func(s string) bool { return s == transfer.SectionRoles })
		has(apply(comparison, rest...), "The site has changed since the comparison", `name="section" value="roles" aria-label="Take: Roles and permissions">`)
		if now, _, _ := front(); strings.Contains(now, `href="/moved"`) || !strings.Contains(now, `width="720"`) {
			t.Error("applied though the site has changed")
		}

		has(apply(menus, transfer.SectionMenus), "The settings are applied", "Applied: 1.", "Couldn't be applied: 1.", "To nowhere")
		if now, _, _ := front(); !strings.Contains(now, `href="/moved"`) {
			t.Error("the menu's new link isn't on the front page")
		}
		_, comparison = s.get(page + "/compare")
		has(apply(comparison, rest...), "The settings are applied", "The roles and permissions weren't taken.", page+"/before")
		now, picture, _ := front()
		has(now, `width="200" height="100"`, "on 20")
		if n := width(picture); n != 200 {
			t.Errorf("the picture's width %d after the style changed", n)
		}
		if _, body := member.get(article); !strings.Contains(body, " - moved</title>") {
			t.Errorf("the article's title isn't the template's: %s", article)
		}

		// The roles, the second step.
		var roleID int
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT id FROM roles WHERE name = ?`), entity.RoleUser).Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.submit("/admin/users/create", "/admin/users/create", url.Values{"password_mode": {"set"}, "username": {"member"}, "email": {"member@example.com"},
			"password": {memberPassword}, "password_confirm": {memberPassword}, "status": {"1"}, "role_id": {strconv.Itoa(roleID)}}); !ok {
			t.Fatal("create the member")
		}
		member.signInAs("member", memberPassword)
		if code, _ := member.get("/create/article"); code == http.StatusOK {
			t.Fatal("a member may write articles already")
		}
		_, comparison = s.get(page + "/compare?chosen=1&section=roles")
		has(comparison, "Gets: <code>create article content</code>", "Every signed-in account gets what it gets")
		_, saved := s.get(page + "/before")
		has(apply(comparison, transfer.SectionRoles), "The settings are applied", "Applied: 1.")
		if code, _ := member.get("/create/article"); code != http.StatusOK {
			t.Errorf("a member writes an article: %d", code)
		}

		// Back, with the settings as they were.
		if code, _ := upload([]byte(saved)); code != http.StatusSeeOther {
			t.Fatalf("the settings as they were: %d", code)
		}
		_, comparison = s.get(page + "/compare")
		apply(comparison, rest...)
		if now, picture, _ := front(); !strings.Contains(now, `width="720" height="405"`) || width(picture) != 720 {
			t.Error("the settings as they were didn't come back")
		}

		var logged int
		if err := db.DB.QueryRow(`SELECT COUNT(*) FROM action_log WHERE type = 'settings.apply'`).Scan(&logged); err != nil || logged != 4 {
			t.Errorf("the action log has %d transfers, want 4 (%v)", logged, err)
		}
		if code, _, _ := post("/reset", url.Values{}); code != http.StatusSeeOther {
			t.Errorf("deleting the file: %d", code)
		}
		if code, _ := s.get(page + "/compare"); code != http.StatusSeeOther {
			t.Errorf("a comparison of no file: %d", code)
		}
		s.checkLog()
	})
}
