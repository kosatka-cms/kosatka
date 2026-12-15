//go:build dbintegration

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestCacheFirstRefreshSeesTheme - the blocks' cache refreshes first once
// everything is wired: a theme's View template reading the theme's
// setting renders in it at the server's start (a page asked at once shows
// it), and nothing is logged as failed.
func TestCacheFirstRefreshSeesTheme(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: Lamp\nregions:\n  - {id: sidebar, label: Sidebar}\nsettings:\n  - id: word\n    label: A word\n    type: text\n    default: lantern\n",
		// index fails on a key that is nil: a setting not there yet.
		"templates/views/lamp.html": `{{define "view_lamp"}}<p class="lamp-word">{{index (dict "lantern" "lit") (themeSetting "word")}}</p>{{end}}`,
		"demo/en.yaml": `site:
  theme: lamp
nodes:
  - {key: hello, type: page, title: Hello}
views:
  - name: lamp
    label: Lamp
    display_type: block
    theme_template: lamp
    fields:
      - {builtin: title, link_to: content}
    filters:
      - {builtin: status, operator: eq, value: "1"}
blocks:
  - {region: sidebar, view: lamp, title: Lamp}
`,
	}
	for name, text := range files {
		path := filepath.Join(dir, "lamp", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths.SetThemesDir(dir)
	t.Cleanup(func() { paths.SetThemesDir("") })

	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSiteOpts(t, db, siteOptions{demoSet: "lamp"}, "en")
		if _, html := s.visitor().get("/"); !strings.Contains(html, `<p class="lamp-word">lit</p>`) {
			t.Errorf("the block isn't rendered with the theme's setting:\n%s", html)
		}
		s.checkLog()
	})
}
