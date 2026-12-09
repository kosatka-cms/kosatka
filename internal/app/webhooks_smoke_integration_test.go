//go:build dbintegration

package app

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/internal/modules/webhooks"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// hookMessage - a request a webhook's receiver got: its body as JSON and
// whether its signature checks out with the webhook's secret.
type hookMessage struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Data   map[string]any
	Signed bool
}

// TestWebhooks - the webhooks module on, a webhook made on its page to a
// receiver here (a private network: allowed for the test): its test
// arrives at once; an article published - created and published, with
// the article as the content API gives it; its edit - updated, the new
// title; a comment - published, its text; every request signed with the
// webhook's secret. The receiver failing - the delivery pending, logged;
// the webhook turned off - given up; deleted - its deliveries gone.
func TestWebhooks(t *testing.T) {
	outbound.SetAllowPrivate(true)
	t.Cleanup(func() { outbound.SetAllowPrivate(false) })
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		var mu sync.Mutex
		var secret string
		var got []hookMessage
		status := http.StatusOK
		recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			ts, _ := strconv.ParseInt(r.Header.Get("webhook-timestamp"), 10, 64)
			mu.Lock()
			defer mu.Unlock()
			sig, _ := webhooks.Sign(secret, r.Header.Get("webhook-id"), ts, body)
			var m hookMessage
			if err := json.Unmarshal(body, &m); err != nil {
				t.Errorf("a body not JSON: %s", body)
			}
			m.Signed = sig != "" && sig == r.Header.Get("webhook-signature") && m.ID == r.Header.Get("webhook-id")
			got = append(got, m)
			w.WriteHeader(status)
		}))
		t.Cleanup(recv.Close)
		// wait - the messages of the types want, once they have all come
		// (the job sends them right after the save, in the background).
		wait := func(want ...string) []hookMessage {
			t.Helper()
			deadline := time.Now().Add(15 * time.Second)
			for {
				mu.Lock()
				var types []string
				for _, m := range got {
					types = append(types, m.Type)
				}
				out := got
				mu.Unlock()
				slices.Sort(types)
				w := slices.Sorted(slices.Values(want))
				if slices.Equal(types, w) {
					mu.Lock()
					got = nil
					mu.Unlock()
					for _, m := range out {
						if !m.Signed {
							t.Errorf("%s: the signature doesn't check out", m.Type)
						}
					}
					return out
				}
				if time.Now().After(deadline) {
					t.Fatalf("got %v, want %v", types, w)
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		of := func(msgs []hookMessage, typ string) hookMessage {
			i := slices.IndexFunc(msgs, func(m hookMessage) bool { return m.Type == typ })
			return msgs[i]
		}

		s := serveSite(t, db)
		s.signIn()
		_, modules := s.get("/admin/config/modules")
		form := settingsFormValues(modules)
		form.Set("module_webhooks", "1")
		form.Set("csrf_token", s.csrf("/admin/config/modules"))
		if resp := s.post("/admin/config/modules", form); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("modules: %d", resp.StatusCode)
		}

		const list = "/admin/config/webhooks"
		hook := url.Values{"csrf_token": {s.csrf(list + "/new")}, "label": {"Receiver"}, "url": {recv.URL + "/hook"}, "enabled": {"1"},
			"events": {"content.created", "content.published", "content.updated", "comment.published"}, "content_types": {"article"}}
		resp := s.post(list, hook)
		where := resp.Header.Get("Location")
		m := regexp.MustCompile(`^/admin/config/webhooks/(\d+)\?success=created$`).FindStringSubmatch(where)
		if resp.StatusCode != http.StatusSeeOther || m == nil {
			t.Fatalf("making the webhook: %d %q\n%s", resp.StatusCode, where, s.log.String())
		}
		page := "/admin/config/webhooks/" + m[1]
		code, edit := s.get(page)
		sm := regexp.MustCompile(`value="(whsec_[^"]+)"`).FindStringSubmatch(edit)
		if code != http.StatusOK || sm == nil {
			t.Fatalf("the webhook's page: %d, no secret", code)
		}
		mu.Lock()
		secret = html.UnescapeString(sm[1])
		mu.Unlock()

		// The test: at once.
		resp = s.post(page+"/test", url.Values{"csrf_token": {s.csrf(page)}})
		if where := resp.Header.Get("Location"); !strings.HasPrefix(where, page+"/deliveries?test=") {
			t.Fatalf("test: %d %q", resp.StatusCode, where)
		}
		ping := wait("ping")
		if ping[0].Data["webhook"] == nil {
			t.Errorf("the test's data: %v", ping[0].Data)
		}

		// An article published: created, published - the article as data.
		_, create := s.get("/create/article")
		body := regexp.MustCompile(`<textarea[^>]*name="(field_\d+)"`).FindStringSubmatch(create)
		if body == nil {
			t.Fatal("no body field on /create/article")
		}
		save := func(path, title string) {
			t.Helper()
			v := url.Values{"csrf_token": {s.csrf(path)}, "title": {title}, body[1]: {"<p>Text</p>"}, "status": {"1"}}
			if resp := s.postMultipart(path, v); resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("POST %s: %d\n%s", path, resp.StatusCode, s.log.String())
			}
		}
		save("/create/article", "Launch")
		msgs := wait("content.created", "content.published")
		pub := of(msgs, "content.published")
		if pub.Data["title"] != "Launch" || pub.Data["type"] != "article" || !strings.HasPrefix(fmt.Sprint(pub.Data["url"]), "http") {
			t.Errorf("published: %v", pub.Data)
		}
		if of(msgs, "content.created").ID == pub.ID {
			t.Error("two events, one message id")
		}
		id := int(pub.Data["id"].(float64))

		// Its edit: updated, as saved.
		save(fmt.Sprintf("/node/%d/edit", id), "Launch edited")
		if upd := wait("content.updated"); upd[0].Data["title"] != "Launch edited" {
			t.Errorf("updated: %v", upd[0].Data)
		}

		// A comment.
		if resp := s.post("/comment/create", url.Values{"csrf_token": {s.csrf(fmt.Sprintf("/node/%d", id))},
			"nid": {strconv.Itoa(id)}, "content": {"A first comment."}}); resp.StatusCode >= 400 {
			t.Fatalf("comment: %d", resp.StatusCode)
		}
		c := wait("comment.published")[0].Data
		content, _ := c["content"].(map[string]any)
		if !strings.Contains(fmt.Sprint(c["body"]), "A first comment.") || content["id"] != float64(id) || c["author"] == nil {
			t.Errorf("comment: %v", c)
		}

		// The receiver failing: pending, in the log.
		mu.Lock()
		status = http.StatusServiceUnavailable
		mu.Unlock()
		save(fmt.Sprintf("/node/%d/edit", id), "Launch again")
		wait("content.updated")
		deadline := time.Now().Add(10 * time.Second)
		var state string
		var attempts, answered int
		for time.Now().Before(deadline) {
			_ = db.DB.QueryRow(`SELECT status, attempts, response_code FROM webhook_deliveries ORDER BY id DESC LIMIT 1`).Scan(&state, &attempts, &answered)
			if attempts == 1 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if state != webhooks.StatusPending || attempts != 1 || answered != http.StatusServiceUnavailable {
			t.Errorf("the failed delivery: %s, %d attempts, %d", state, attempts, answered)
		}
		if code, log := s.get(page + "/deliveries"); code != http.StatusOK || !strings.Contains(log, "content.updated") || !strings.Contains(log, "503") {
			t.Errorf("the deliveries' page: %d", code)
		}

		for _, p := range []string{list, list + "/new"} {
			if code, body := s.get(p); code != http.StatusOK || (p == list && !strings.Contains(body, "Receiver")) {
				t.Errorf("%s: %d", p, code)
			}
		}

		// Turned off: the pending one given up.
		off := url.Values{"csrf_token": {s.csrf(page)}, "label": {"Receiver"}, "url": {recv.URL + "/hook"}, "events": {"content.updated"}}
		if resp := s.post(page, off); resp.Header.Get("Location") != page+"?success=saved" {
			t.Fatalf("turning it off: %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		_ = db.DB.QueryRow(`SELECT status FROM webhook_deliveries ORDER BY id DESC LIMIT 1`).Scan(&state)
		if state != webhooks.StatusFailed {
			t.Errorf("a turned-off webhook's pending delivery: %s", state)
		}

		// Deleted, with its deliveries.
		if resp := s.post(page+"/delete", url.Values{"csrf_token": {s.csrf(list)}}); resp.Header.Get("Location") != list+"?success=deleted" {
			t.Fatalf("delete: %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		var left int
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM webhook_deliveries`).Scan(&left)
		if left != 0 {
			t.Errorf("%d deliveries left", left)
		}
		s.checkLog()
	})
}
