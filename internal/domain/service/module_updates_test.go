package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestParseProxyVersions - a proxy's version list: the releases, the
// newest first, once each; pre-releases and what isn't a version left
// out.
func TestParseProxyVersions(t *testing.T) {
	got := parseProxyVersions("v0.1.0\nv0.1.10\nv0.1.2 2026-12-01T00:00:00Z\nv0.2.0-rc.1\nlatest\n\nv0.1.10\nv1\n")
	var versions []string
	for _, r := range got {
		versions = append(versions, r.Version)
	}
	if strings.Join(versions, " ") != "v0.1.10 v0.1.2 v0.1.0" {
		t.Errorf("versions: %v", versions)
	}
	if got := parseProxyVersions(""); len(got) != 0 {
		t.Errorf("an empty list: %v", got)
	}
}

// moduleServer - a module proxy and GitHub's API in one: versions by
// module path (EscapePath'd), releases by owner/repo; a path it lacks
// answers 404. It counts the requests by URL and answers 304 to a
// request with the list's ETag.
type moduleServer struct {
	*httptest.Server
	mu       sync.Mutex
	versions map[string]string
	releases map[string]string
	fail     bool
	requests map[string]int
}

func newModuleServer(t *testing.T) *moduleServer {
	t.Helper()
	s := &moduleServer{versions: map[string]string{}, releases: map[string]string{}, requests: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.requests[r.URL.Path]++
		if s.fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		var body string
		var ok bool
		if repo, found := strings.CutPrefix(r.URL.Path, "/repos/"); found {
			body, ok = s.releases[strings.TrimSuffix(repo, "/releases")]
		} else {
			body, ok = s.versions[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/@v/list")]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		etag := `"` + body + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *moduleServer) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

// TestModuleUpdatesCheck - each module's versions from the proxy; the
// notes of one with a newer release from GitHub (a Security heading
// marks it), a release without notes links to the changes; a local copy,
// a private module and one the proxy lacks left out.
func TestModuleUpdatesCheck(t *testing.T) {
	srv := newModuleServer(t)
	srv.versions["github.com/you/kosatka-module-notes"] = "v0.1.0\nv0.1.1\nv0.1.2\n"
	srv.versions["github.com/you/kosatka-module-!big"] = "v1.0.0\n"
	srv.versions["example.com/kosatka-module-plain"] = "v0.2.0\nv0.3.0\n"
	srv.releases["you/kosatka-module-notes"] = `[
	  {"tag_name": "v0.1.2", "html_url": "https://github.com/you/kosatka-module-notes/releases/tag/v0.1.2", "body": "## Security\n\nA fix."}
	]`
	t.Setenv("GONOPROXY", "")
	t.Setenv("GOPRIVATE", "corp.example.com/*")
	sources := []GoModuleSource{
		{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.0", Uses: []GoModuleUse{{Name: "Notes"}}},
		{Path: "github.com/you/kosatka-module-Big", Version: "v1.0.0", Uses: []GoModuleUse{{Name: "Big"}}},
		{Path: "example.com/kosatka-module-plain", Version: "v0.2.1-0.20261111222501-045f66eb42bc", Uses: []GoModuleUse{{Name: "s3", Storage: true}}},
		{Path: "github.com/you/kosatka-module-wip", Local: true, Uses: []GoModuleUse{{Name: "Wip"}}},
		{Path: "corp.example.com/kosatka-module-secret", Version: "v0.1.0", Uses: []GoModuleUse{{Name: "Secret"}}},
		{Path: "github.com/you/kosatka-module-gone", Version: "v0.1.0", Uses: []GoModuleUse{{Name: "Gone"}}},
	}
	u := NewModuleUpdates(srv.URL+"/", sources, quietLogger())
	u.githubAPI = srv.URL
	if !u.Enabled() {
		t.Fatal("not enabled")
	}
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := srv.count("/corp.example.com/kosatka-module-secret/@v/list"); n != 0 {
		t.Errorf("a private module's path sent to the proxy (%d)", n)
	}
	st := u.Status()
	if st.Err != "" || st.Checked.IsZero() || len(st.Modules) != len(sources) {
		t.Fatalf("status: %+v", st)
	}
	notes, _ := st.For("github.com/you/kosatka-module-notes")
	if len(notes.Newer) != 2 || notes.Newest().Version != "v0.1.2" || !notes.Security() ||
		notes.Newest().URL != "https://github.com/you/kosatka-module-notes/releases/tag/v0.1.2" {
		t.Errorf("notes: %+v", notes)
	}
	if r := notes.Newer[1]; r.Version != "v0.1.1" || r.Security || r.URL != "https://github.com/you/kosatka-module-notes/compare/v0.1.0...v0.1.1" {
		t.Errorf("a release without notes: %+v", r)
	}
	if big, _ := st.For("github.com/you/kosatka-module-Big"); big.Available() || big.Skipped != "" {
		t.Errorf("the latest release: %+v", big)
	}
	if n := srv.count("/repos/you/kosatka-module-Big/releases"); n != 0 {
		t.Errorf("notes read without a newer release (%d)", n)
	}
	// A commit after v0.2.0: v0.3.0 is newer; not on GitHub, no notes.
	plain, _ := st.For("example.com/kosatka-module-plain")
	if plain.Newest().Version != "v0.3.0" || plain.Newest().URL != "" || len(plain.Newer) != 1 {
		t.Errorf("a commit: %+v", plain)
	}
	for path, want := range map[string]string{
		"github.com/you/kosatka-module-wip":      SkippedLocal,
		"corp.example.com/kosatka-module-secret": SkippedPrivate,
		"github.com/you/kosatka-module-gone":     SkippedNotFound,
	} {
		if m, _ := st.For(path); m.Skipped != want || m.Available() {
			t.Errorf("%s: %+v, want skipped %q", path, m, want)
		}
	}
	if got := len(st.Available()); got != 2 || !st.Security() {
		t.Errorf("available: %d, security %v", got, st.Security())
	}

	// Again: the lists unchanged (ETag), the module the proxy lacks not
	// asked again.
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := srv.count("/github.com/you/kosatka-module-gone/@v/list"); n != 1 {
		t.Errorf("a module the proxy lacks asked %d times", n)
	}
	if again, _ := u.Status().For("github.com/you/kosatka-module-notes"); again.Newest().Version != "v0.1.2" || !again.Security() {
		t.Errorf("after an unchanged list: %+v", again)
	}

	// A failure: in the status, what the last check found kept.
	srv.mu.Lock()
	srv.fail = true
	srv.mu.Unlock()
	if err := u.Check(context.Background()); err == nil {
		t.Fatal("no error from a failing proxy")
	}
	st = u.Status()
	if st.Err == "" || len(st.Available()) != 2 {
		t.Errorf("after a failure: %+v", st)
	}
}

// TestModuleUpdatesOff - no proxy, or nothing to check: no job runs.
func TestModuleUpdatesOff(t *testing.T) {
	src := []GoModuleSource{{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.0"}}
	if NewModuleUpdates("", src, quietLogger()).Enabled() {
		t.Error("enabled without a proxy")
	}
	if NewModuleUpdates("https://proxy.example", nil, quietLogger()).Enabled() {
		t.Error("enabled without modules")
	}
	if NewModuleUpdates("https://proxy.example", []GoModuleSource{{Path: "github.com/you/x", Local: true}}, quietLogger()).Enabled() {
		t.Error("enabled with a local copy only")
	}
	var nilUpdates *ModuleUpdates
	if !nilUpdates.Status().Off || nilUpdates.Enabled() {
		t.Error("a nil check")
	}
	if st := NewModuleUpdates("", src, quietLogger()).Status(); !st.Off || len(st.Modules) != 1 {
		t.Errorf("off: %+v", st)
	}
}

// TestModuleUpdatesDue - the first check a minute after the start, then
// a day after a success, an hour after a failure.
func TestModuleUpdatesDue(t *testing.T) {
	srv := newModuleServer(t)
	srv.versions["github.com/you/kosatka-module-notes"] = "v0.1.0\n"
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	u := NewModuleUpdates(srv.URL, []GoModuleSource{{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.0"}}, quietLogger())
	u.now = func() time.Time { return now }
	u.sched = updateSchedule{started: now}
	job := u.Job()
	list := "/github.com/you/kosatka-module-notes/@v/list"
	run := func(after time.Duration, want int) {
		t.Helper()
		now = now.Add(after)
		if err := job.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := srv.count(list); n != want {
			t.Fatalf("after %v: %d requests, want %d", after, n, want)
		}
	}
	run(30*time.Second, 0)
	run(30*time.Second, 1)
	run(23*time.Hour, 1)
	srv.mu.Lock()
	srv.fail = true
	srv.mu.Unlock()
	run(time.Hour, 2)
	run(30*time.Minute, 2)
	run(30*time.Minute, 3)
}

// TestCheckModuleUpdates - the status report's line: none without
// modules from outside the engine; off; not checked yet; up to date;
// a warning for a newer release, an error for a security one; what
// isn't checked and why.
func TestCheckModuleUpdates(t *testing.T) {
	ctx := context.Background()
	line := func(st ModuleUpdateStatus) []entity.Requirement {
		return CheckModuleUpdates(func() ModuleUpdateStatus { return st })(ctx)
	}
	if got := line(ModuleUpdateStatus{}); len(got) != 0 {
		t.Errorf("no modules: %+v", got)
	}
	notes := ModuleUpdate{Path: "github.com/you/kosatka-module-notes", Current: "v0.1.0", Uses: []GoModuleUse{{Name: "Notes"}, {Name: "s3", Storage: true}}}
	wip := ModuleUpdate{Path: "github.com/you/kosatka-module-wip", Skipped: SkippedLocal, Uses: []GoModuleUse{{Name: "Wip"}}}
	checked := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	off := line(ModuleUpdateStatus{Off: true, Modules: []ModuleUpdate{notes}})
	if len(off) != 1 || off[0].Value != "Off" || off[0].Severity != entity.RequirementOK {
		t.Errorf("off: %+v", off)
	}
	if r := line(ModuleUpdateStatus{Modules: []ModuleUpdate{notes}})[0]; r.Value != "Not checked yet" {
		t.Errorf("not checked yet: %+v", r)
	}
	if r := line(ModuleUpdateStatus{Err: "down", Modules: []ModuleUpdate{notes}})[0]; r.Value != "Couldn't check" || !strings.Contains(r.Description, "down") {
		t.Errorf("couldn't check: %+v", r)
	}
	if r := line(ModuleUpdateStatus{Modules: []ModuleUpdate{wip}})[0]; r.Value != "Not checked" || !strings.Contains(r.Description, "Wip - a local copy") {
		t.Errorf("a local copy only: %+v", r)
	}
	upToDate := line(ModuleUpdateStatus{Checked: checked, Modules: []ModuleUpdate{notes, wip}})[0]
	if upToDate.Value != "Up to date" || upToDate.Severity != entity.RequirementOK || !strings.Contains(upToDate.Description, "1 module checked") || !strings.Contains(upToDate.Description, "Wip - a local copy") {
		t.Errorf("up to date: %+v", upToDate)
	}

	newer := notes
	newer.Newer = []Release{{Version: "v0.1.1", URL: "https://github.com/you/kosatka-module-notes/compare/v0.1.0...v0.1.1"}}
	warn := line(ModuleUpdateStatus{Checked: checked, Modules: []ModuleUpdate{newer, wip}})[0]
	if warn.Severity != entity.RequirementWarning || warn.Value != "A newer release of 1 module is out" ||
		!strings.Contains(warn.Description, "Notes, s3 (file storage) (github.com/you/kosatka-module-notes): v0.1.1 is out, this site has v0.1.0.") ||
		!strings.Contains(warn.Description, `href="https://github.com/you/kosatka-module-notes/compare/v0.1.0...v0.1.1"`) ||
		!strings.Contains(warn.Description, "<code>app module add github.com/you/kosatka-module-notes@v0.1.1</code>") {
		t.Errorf("a newer release: %+v", warn)
	}
	security := newer
	security.Newer = []Release{{Version: "v0.1.1", Security: true}}
	if r := line(ModuleUpdateStatus{Checked: checked, Modules: []ModuleUpdate{security}})[0]; r.Severity != entity.RequirementError || !strings.Contains(r.Description, "a security update") {
		t.Errorf("a security release: %+v", r)
	}
	// Placeholders escaped: a module path can't add markup.
	evil := newer
	evil.Path = `github.com/you/<b>x</b>`
	if r := line(ModuleUpdateStatus{Checked: checked, Modules: []ModuleUpdate{evil}})[0]; strings.Contains(r.Description, "<b>") {
		t.Errorf("not escaped: %s", r.Description)
	}
}

// TestModuleSourceOf - an engine's module: from the engine; one from
// outside it: its Go module from the build, its version, a newer release
// the check found.
func TestModuleSourceOf(t *testing.T) {
	if src := ModuleSourceOf(entity.Module{Name: "polls"}, ModuleUpdateStatus{}); src != (entity.ModuleSource{}) {
		t.Errorf("the engine's: %+v", src)
	}
	if src := ModuleSourceOf(entity.Module{Name: "x", External: true, GoModule: "example.com/not-in-the-build"}, ModuleUpdateStatus{}); !src.External || src.Path != "" {
		t.Errorf("not in the build: %+v", src)
	}
	// golang.org/x/mod: a dependency of the test binary, a release.
	st := ModuleUpdateStatus{Modules: []ModuleUpdate{{Path: "golang.org/x/mod", Current: "v0.1.0", Newer: []Release{{Version: "v99.0.0", URL: "https://example.com/notes", Security: true}}}}}
	src := ModuleSourceOf(entity.Module{Name: "x", External: true, GoModule: "golang.org/x/mod"}, st)
	if src.Path != "golang.org/x/mod" || src.Release == "" || src.Repository != "" || src.Latest != "v99.0.0" || src.LatestURL != "https://example.com/notes" || !src.Security {
		t.Errorf("a dependency: %+v", src)
	}
	sources := ModuleSources([]GoModuleUse{
		{Path: "golang.org/x/mod", Name: "One"},
		{Path: "golang.org/x/mod", Name: "s3", Storage: true},
		{Path: "github.com/kosatka-cms/kosatka", Name: "Engine's"},
		{Path: "", Name: "Unknown"},
		{Path: "example.com/not-in-the-build", Name: "Missing"},
	})
	if len(sources) != 1 || sources[0].Path != "golang.org/x/mod" || len(sources[0].Uses) != 2 || sources[0].Version == "" {
		t.Errorf("sources: %+v", sources)
	}
}
