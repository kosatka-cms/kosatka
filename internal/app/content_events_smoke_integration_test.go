//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestContentEvents - the content's listeners (modulekit.OnContentChanged)
// are told of the changes made the site's ways: an article created
// public - created, published; a draft - created; its form's edit -
// updated; the content page's unpublish and the bulk publish -
// unpublished, published; deleted - to the trash - and restored; deleted
// for good from the trash - nothing more.
func TestContentEvents(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		s.signIn()
		var mu sync.Mutex
		var told []string
		service.RegisterContentChanged("", func(_ context.Context, c service.ContentChange) error {
			mu.Lock()
			defer mu.Unlock()
			told = append(told, fmt.Sprintf("%s:%s", c.Kind, c.Node.Title))
			return nil
		})
		t.Cleanup(service.ResetContentChanged)
		events := func() string {
			mu.Lock()
			defer mu.Unlock()
			out := strings.Join(told, " ")
			told = nil
			return out
		}

		_, form := s.get("/create/article")
		body := regexp.MustCompile(`<textarea[^>]*name="(field_\d+)"`).FindStringSubmatch(form)
		if body == nil {
			t.Fatal("no body field on /create/article")
		}
		save := func(path, title, status string) {
			t.Helper()
			v := url.Values{"csrf_token": {s.csrf(path)}, "title": {title}, body[1]: {"<p>Text</p>"}, "status": {status}}
			if resp := s.postMultipart(path, v); resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("POST %s %q: %d\n%s", path, title, resp.StatusCode, s.log.String())
			}
		}
		check := func(step, want string) {
			t.Helper()
			if got := events(); got != want {
				t.Errorf("%s: told %q, want %q", step, got, want)
			}
		}

		save("/create/article", "Launch", "1")
		check("created public", "created:Launch published:Launch")
		save("/create/article", "Draft", "0")
		check("created a draft", "created:Draft")

		var id int
		if err := db.DB.QueryRow(`SELECT id FROM nodes WHERE title = 'Launch'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		edit := fmt.Sprintf("/node/%d/edit", id)
		save(edit, "Launch edited", "1")
		check("edited", "updated:Launch edited")

		if resp := s.post(fmt.Sprintf("/node/%d/unpublish", id), url.Values{"csrf_token": {s.csrf("/admin/content")}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("unpublish: %d", resp.StatusCode)
		}
		check("unpublished", "unpublished:Launch edited")
		req, _ := http.NewRequest(http.MethodPost, s.base+"/api/admin/bulk/content", bytes.NewBufferString(fmt.Sprintf(`{"action":"status_publish","ids":[%d]}`, id)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", s.csrf("/admin/content"))
		resp, err := s.client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("bulk publish: %v %v", err, resp)
		}
		_ = resp.Body.Close()
		check("bulk published", "published:Launch edited")

		del := fmt.Sprintf("/node/%d/delete", id)
		if resp := s.post(del, url.Values{"csrf_token": {s.csrf(del)}}); resp.StatusCode != http.StatusFound {
			t.Fatalf("delete: %d", resp.StatusCode)
		}
		check("to the trash", "deleted:Launch edited")
		trash := "/admin/content/trash"
		if resp := s.post(fmt.Sprintf("%s/%d/restore", trash, id), url.Values{"csrf_token": {s.csrf(trash)}}); !strings.Contains(resp.Header.Get("Location"), "success=restored") {
			t.Fatalf("restore: %s", resp.Header.Get("Location"))
		}
		check("restored", "restored:Launch edited")
		_ = s.post(del, url.Values{"csrf_token": {s.csrf(del)}})
		if resp := s.post(fmt.Sprintf("%s/%d/delete", trash, id), url.Values{"csrf_token": {s.csrf(trash)}}); !strings.Contains(resp.Header.Get("Location"), "success=deleted") {
			t.Fatalf("delete for good: %s", resp.Header.Get("Location"))
		}
		check("deleted, then deleted for good", "deleted:Launch edited")
	})
}
