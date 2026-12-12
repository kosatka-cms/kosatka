//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// testPageSource - a made-up source with a page in the admin: a file of
// "old address: title" lines, each an article in a text format of the
// import's own, redirected from its old address.
func testPageSource() importkit.Source {
	return importkit.Source{
		Name: "testpage", Module: testImportModule, Summary: "a list of notes", Args: "<notes.txt>",
		New: func(fs *flag.FlagSet) importkit.Runner {
			typ := fs.String("type", "article", "the content type")
			topics := fs.String("topics", "topics", "the vocabulary")
			return func(ctx context.Context, imp importkit.Import, args []string) error {
				data, err := os.ReadFile(args[0])
				if err != nil {
					return err
				}
				if err := imp.Origin(ctx, "notes"); err != nil {
					return err
				}
				n := 0
				defer func() { _, _ = fmt.Fprintf(imp.Out(), "notes: %d, dry run: %v\n", n, imp.DryRun()) }()
				ct, err := imp.ContentType(ctx, *typ)
				if err != nil || ct == nil {
					return fmt.Errorf("the type %s: %w", *typ, err)
				}
				var format *importkit.TextFormat
				if !imp.DryRun() {
					if _, _, err := imp.Vocabulary(ctx, *topics, "Topics"); err != nil {
						return err
					}
					if format, err = imp.TextFormat(ctx, "notes_html"); err != nil {
						return err
					}
					if format == nil {
						if format, err = imp.CreateTextFormat(ctx, importkit.NewTextFormat{Name: "notes_html", Label: "Notes", Tags: "p mark"}); err != nil {
							return err
						}
						if _, err := imp.AllowTextFormat(ctx, ct, format.ID); err != nil {
							return err
						}
					}
				}
				for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
					old, title, ok := strings.Cut(line, ": ")
					if !ok {
						return errors.New("not a note: " + line)
					}
					if _, ok := imp.Imported("note", old); ok {
						continue
					}
					n++
					imp.Progress(fmt.Sprintf("notes: %d", n))
					if imp.DryRun() {
						continue
					}
					if err := imp.Tx(ctx, func(ctx context.Context) error {
						id, path, err := imp.CreateNode(ctx, importkit.Node{Type: ct, Title: title, Published: true, Body: "<p>About <mark>" + title + "</mark>.</p>", BodyFormat: format})
						if err != nil {
							return err
						}
						if err := imp.Redirect(ctx, path, old); err != nil {
							return err
						}
						return imp.Record(ctx, "note", old, id)
					}); err != nil {
						return err
					}
				}
				return nil
			}
		},
		Page: &importkit.Page{
			Title: "Import notes", Description: "Brings a list of notes.",
			File: &importkit.FileInput{Label: "Notes", Extensions: []string{".txt"}},
			Options: []importkit.Option{
				{Flag: "type", Label: "Notes become", Kind: importkit.OptionContentType},
				{Flag: "topics", Label: "Topics", Kind: importkit.OptionVocabulary},
			},
		},
	}
}

// TestImportPage imports through a source's page in the admin, as the
// browser does: not a guest's; the file uploaded in parts; the check - a
// dry run - changes nothing; the import brings the content, and the site
// takes it without a restart: the redirects from the old addresses lead
// to it, the new text format's text shows; the file is deleted, the
// report stays; the action log has the import. A newer file sent with the
// form (no script) brings only what is new. The module off - no page.
// WordPress's page is there, and tells a file of another kind.
func TestImportPage(t *testing.T) {
	importkit.Register(testPageSource())
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		const page = importkit.PagesPath + "/testpage"
		if code, _ := s.get(page); code == http.StatusOK {
			t.Error("a guest sees the import")
		}
		s.signIn()
		csrf := s.csrf(page)
		count := func(query string) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(query).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		// send posts body as the page's script does; the JSON answered.
		send := func(path, typ string, body []byte) (int, map[string]any) {
			t.Helper()
			req, err := http.NewRequest(http.MethodPost, s.base+path, bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", typ)
			req.Header.Set("X-CSRF-Token", csrf)
			resp, err := s.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			data, _ := io.ReadAll(resp.Body)
			var got map[string]any
			_ = json.Unmarshal(data, &got)
			return resp.StatusCode, got
		}
		start := func(path string, form url.Values) {
			t.Helper()
			form.Set("csrf_token", csrf)
			if resp := s.post(path, form); resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("POST %s: %d", path, resp.StatusCode)
			}
		}
		// wait waits for the run under way to end: the page after it.
		wait := func(page string) string {
			t.Helper()
			for range 300 {
				code, status := s.get(page + "/status")
				if code != http.StatusOK {
					t.Fatalf("the status: %d %s", code, status)
				}
				if strings.Contains(status, `"running":false`) {
					_, body := s.get(page)
					return body
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("the run didn't end")
			return ""
		}
		expect := func(body string, wants ...string) {
			t.Helper()
			for _, want := range wants {
				if !strings.Contains(body, want) {
					t.Errorf("the page has no %q:\n%s", want, body)
				}
			}
		}

		_, body := s.get(page)
		expect(body, "Brings a list of notes.", `<option value="article" selected>`, `<option value="topics" selected>topics (the import adds it)</option>`)
		if code, answer := send(page+"/file", "application/json", []byte(`{"name":"notes.exe","size":10}`)); code != http.StatusConflict || answer["error"] == "" {
			t.Errorf("a file of another type: %d %v", code, answer)
		}

		notes := "/2024/roses/: Roses in May\n/2024/ivy/: Ivy on the wall\n"
		code, answer := send(page+"/file", "application/json", fmt.Appendf(nil, `{"name":"notes.txt","size":%d}`, len(notes)))
		if code != http.StatusOK {
			t.Fatalf("the upload: %d %v", code, answer)
		}
		for offset := 0; offset < len(notes); offset += 20 {
			part := notes[offset:min(offset+20, len(notes))]
			if code, got := send(fmt.Sprintf("%s/file/%v?offset=%d", page, answer["id"], offset), "application/octet-stream", []byte(part)); code != http.StatusOK || got["received"] != float64(offset+len(part)) {
				t.Fatalf("the part at %d: %d %v", offset, code, got)
			}
		}
		nodes := count(`SELECT COUNT(*) FROM nodes`)
		start(page+"/check", url.Values{"type": {"article"}, "topics": {"topics"}})
		expect(wait(page), "What the import would bring", "notes: 2, dry run: true", "Uploaded: notes.txt")
		if n := count(`SELECT COUNT(*) FROM nodes`); n != nodes {
			t.Errorf("the check changed the site: %d nodes, were %d", n, nodes)
		}
		if code, _ := s.get("/2024/roses/"); code != http.StatusNotFound {
			t.Errorf("an old address before the import: %d", code)
		}

		start(page+"/run", url.Values{})
		body = wait(page)
		expect(body, ">Imported</h2>", "notes: 2, dry run: false", "redirects from the old addresses: 4", `<option value="topics" selected>Topics</option>`)
		if strings.Contains(body, "Restart the site") {
			t.Error("the page asks for a restart")
		}
		if files, _ := filepath.Glob(filepath.Join(paths.PrivateFilesDir(), importsDir, "testpage", "file*")); len(files) != 0 {
			t.Errorf("the imported file is kept: %v", files)
		}
		resp, err := s.client.Get(s.base + "/2024/roses/")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusMovedPermanently || !strings.Contains(resp.Header.Get("Location"), "roses-in-may") {
			t.Errorf("the old address: %d → %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		if code, body := s.get("/" + strings.TrimPrefix(strings.TrimPrefix(resp.Header.Get("Location"), s.base), "/")); code != http.StatusOK || !strings.Contains(body, "<mark>Roses in May</mark>") {
			t.Errorf("the new address: %d, the text's mark: %v", code, strings.Contains(body, "<mark>"))
		}
		if n := count(`SELECT COUNT(*) FROM action_log WHERE type = 'import.run'`); n != 1 {
			t.Errorf("the action log has %d imports, want 1", n)
		}

		// No script: the file goes with the form.
		if resp := s.postUploads(page+"/check", url.Values{"csrf_token": {csrf}, "type": {"article"}, "topics": {"topics"}},
			[]upload{{"file", "more.txt", notes + "/2024/moss/: Moss under the oak\n"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("the form with the file: %d", resp.StatusCode)
		}
		expect(wait(page), "notes: 1, dry run: true", "Uploaded: more.txt")
		start(page+"/run", url.Values{})
		expect(wait(page), "notes: 1, dry run: false")
		if n := count(`SELECT COUNT(*) FROM nodes`); n != nodes+3 {
			t.Errorf("%d nodes after both imports, want %d", n, nodes+3)
		}

		service.SetModules(map[string]bool{testImportModule: false})
		if code, _ := s.get(page); code != http.StatusNotFound {
			t.Errorf("the module off: %d", code)
		}
		service.SetModules(map[string]bool{testImportModule: true})

		const wordpress = importkit.PagesPath + "/wordpress"
		_, body = s.get(wordpress)
		expect(body, "Import from WordPress", `<option value="article" selected>`, `<option value="page" selected>`)
		if strings.Contains(body, `name="uploads"`) {
			t.Error("the page asks for a directory of the server")
		}
		if resp := s.postUploads(wordpress+"/check", url.Values{"csrf_token": {csrf}, "post-type": {"article"}, "page-type": {"page"}, "categories": {"category"}, "tags": {"tag"}},
			[]upload{{"file", "feed.xml", "<html><body>Not an export</body></html>"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("WordPress's form: %d", resp.StatusCode)
		}
		expect(wait(wordpress), "The check failed", "The file isn&#39;t a WordPress export (WXR).")
		// The file's fault, not an error of the site.
		s.checkLog()
	})
}
