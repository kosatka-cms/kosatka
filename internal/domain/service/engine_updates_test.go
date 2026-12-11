package service

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// releasesJSON - a list in GitHub's format: two releases newer than
// v0.2.3 (one with a Security section), the current one, a draft, a
// pre-release, a pre-release tag and a tag that isn't a version.
const releasesJSON = `[
  {"tag_name": "v0.2.4", "html_url": "https://github.com/kosatka-cms/kosatka/releases/tag/v0.2.4", "published_at": "2026-12-11T10:00:00Z",
   "body": "## Highlights\n\nWebhooks.\n\n### Security fixes\n\nA check."},
  {"tag_name": "v0.2.10", "html_url": "https://github.com/kosatka-cms/kosatka/releases/tag/v0.2.10", "published_at": "2026-12-20T10:00:00Z",
   "body": "## Highlights\n\nMore.\n\nNo security issues here."},
  {"tag_name": "v0.2.3", "html_url": "javascript:alert(1)", "published_at": "2026-12-09T22:20:38Z", "body": ""},
  {"tag_name": "v0.3.0", "draft": true, "body": ""},
  {"tag_name": "v0.2.11", "prerelease": true, "body": ""},
  {"tag_name": "v0.4.0-rc.1", "body": ""},
  {"tag_name": "latest", "body": ""}
]`

// TestParseGitHubReleases - the published releases, the newest first by
// version (not by order or name), the Security heading, a link only of
// http(s).
func TestParseGitHubReleases(t *testing.T) {
	got, err := parseGitHubReleases([]byte(releasesJSON))
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, r := range got {
		versions = append(versions, r.Version)
	}
	if strings.Join(versions, " ") != "v0.2.10 v0.2.4 v0.2.3" {
		t.Fatalf("releases %v", versions)
	}
	if got[0].Security || !got[1].Security || got[2].Security {
		t.Errorf("security: %+v", got)
	}
	if got[0].URL == "" || got[2].URL != "" {
		t.Errorf("links: %q, %q", got[0].URL, got[2].URL)
	}
	if !got[0].Published.Equal(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("published %v", got[0].Published)
	}
	if _, err := parseGitHubReleases([]byte(`{"message": "Not Found"}`)); err == nil {
		t.Error("an object read as a list")
	}
}

// releasesServer - a list at its URL with an ETag: a request with the
// ETag gets 304; fail makes it answer 500. requests counts the requests,
// lastAgent / lastMatch - the last User-Agent and If-None-Match.
type releasesServer struct {
	*httptest.Server
	fail      atomic.Bool
	requests  atomic.Int32
	lastAgent atomic.Value
	lastMatch atomic.Value
}

func newReleasesServer(t *testing.T, body string) *releasesServer {
	s := &releasesServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		s.lastAgent.Store(r.Header.Get("User-Agent"))
		s.lastMatch.Store(r.Header.Get("If-None-Match"))
		if s.fail.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	return s
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestEngineUpdatesCheck - a check reads the list; the next one sends its
// ETag and keeps the list on 304; a failure is kept with what the last
// read found.
func TestEngineUpdatesCheck(t *testing.T) {
	srv := newReleasesServer(t, releasesJSON)
	u := NewEngineUpdates(srv.URL, "v0.2.3", quietLogger())
	ctx := context.Background()

	if st := u.Status(); !st.Checked.IsZero() || st.Available() || st.Off {
		t.Fatalf("before a check: %+v", st)
	}
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	st := u.Status()
	if st.Checked.IsZero() || st.Err != "" || len(st.Newer) != 2 || st.Newest().Version != "v0.2.10" || st.Latest.Version != "v0.2.10" || !st.Security() {
		t.Fatalf("after a check: %+v", st)
	}
	if agent := srv.lastAgent.Load(); agent != "Kosatka" {
		t.Errorf("User-Agent %q", agent)
	}

	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if match := srv.lastMatch.Load(); match != `"v1"` {
		t.Errorf("If-None-Match %q", match)
	}
	if st := u.Status(); len(st.Newer) != 2 {
		t.Errorf("after 304: %+v", st)
	}

	srv.fail.Store(true)
	if err := u.Check(ctx); err == nil {
		t.Fatal("a failure not returned")
	}
	if st := u.Status(); st.Err == "" || st.Checked.IsZero() || len(st.Newer) != 2 {
		t.Errorf("after a failure: %+v", st)
	}

	// The newest release itself: nothing newer.
	latest := NewEngineUpdates(srv.URL, "v0.2.10", quietLogger())
	srv.fail.Store(false)
	if err := latest.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if st := latest.Status(); st.Available() || st.Security() {
		t.Errorf("on the newest: %+v", st)
	}
}

// TestEngineUpdatesOff - no address or no release: no job runs, no
// request.
func TestEngineUpdatesOff(t *testing.T) {
	srv := newReleasesServer(t, releasesJSON)
	for _, u := range []*EngineUpdates{NewEngineUpdates("", "v0.2.3", quietLogger()), NewEngineUpdates(srv.URL, "", quietLogger())} {
		if u.Enabled() || u.Check(context.Background()) == nil {
			t.Errorf("%+v: enabled", u.Status())
		}
	}
	if n := srv.requests.Load(); n != 0 {
		t.Errorf("%d requests", n)
	}
	if st := NewEngineUpdates("", "v0.2.3", nil).Status(); !st.Off {
		t.Errorf("no address: %+v", st)
	}
	var none *EngineUpdates
	if st := none.Status(); !st.Off || none.Enabled() {
		t.Errorf("nil: %+v", st)
	}
}

// TestEngineUpdatesDue - the first check a minute after the start, then
// a day after a success, an hour after a failure.
func TestEngineUpdatesDue(t *testing.T) {
	srv := newReleasesServer(t, releasesJSON)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	u := NewEngineUpdates(srv.URL, "v0.2.3", quietLogger())
	u.now = func() time.Time { return now }
	u.sched = updateSchedule{started: now}
	job := u.Job()
	run := func(after time.Duration) {
		now = now.Add(after)
		if err := job.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	run(30 * time.Second)
	if n := srv.requests.Load(); n != 0 {
		t.Fatalf("%d requests in the first minute", n)
	}
	run(30 * time.Second)
	if n := srv.requests.Load(); n != 1 {
		t.Fatalf("%d requests after a minute", n)
	}
	run(23 * time.Hour)
	if n := srv.requests.Load(); n != 1 {
		t.Fatalf("%d requests within a day", n)
	}
	srv.fail.Store(true)
	run(time.Hour)
	if n := srv.requests.Load(); n != 2 {
		t.Fatalf("%d requests after a day", n)
	}
	run(30 * time.Minute)
	if n := srv.requests.Load(); n != 2 {
		t.Fatalf("%d requests within an hour of a failure", n)
	}
	run(30 * time.Minute)
	if n := srv.requests.Load(); n != 3 {
		t.Fatalf("%d requests an hour after a failure", n)
	}
	if job.Name != EngineUpdatesJobName || job.Every != SchedulerTick {
		t.Errorf("job %+v", job)
	}
}

// TestCheckEngineUpdates - the status report's line in each state.
func TestCheckEngineUpdates(t *testing.T) {
	checked := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	release := Release{Version: "v0.2.10", URL: "https://example.com/releases/v0.2.10"}
	for _, c := range []struct {
		name     string
		st       EngineUpdateStatus
		severity entity.RequirementSeverity
		value    string
		desc     string
	}{
		{"not a release build", EngineUpdateStatus{Off: true}, entity.RequirementOK, "Not checked", "Not a release build"},
		{"off", EngineUpdateStatus{Current: "v0.2.3", Off: true}, entity.RequirementOK, "Off", "updates_url"},
		{"not yet", EngineUpdateStatus{Current: "v0.2.3"}, entity.RequirementOK, "Not checked yet", "a minute after the start"},
		{"failed", EngineUpdateStatus{Current: "v0.2.3", Err: "connection refused"}, entity.RequirementOK, "Couldn't check", "connection refused"},
		{"latest", EngineUpdateStatus{Current: "v0.2.10", Checked: checked, Latest: release}, entity.RequirementOK, "v0.2.10 - the latest release", ""},
		{"latest, then failed", EngineUpdateStatus{Current: "v0.2.10", Checked: checked, Err: "timeout"}, entity.RequirementOK, "the latest release", "timeout"},
		{"newer", EngineUpdateStatus{Current: "v0.2.3", Checked: checked, Newer: []Release{release, {Version: "v0.2.4"}}},
			entity.RequirementWarning, "v0.2.10 is out (this site: v0.2.3)", `2 releases since this site's. <a href="https://example.com/releases/v0.2.10"`},
		{"security", EngineUpdateStatus{Current: "v0.2.3", Checked: checked, Newer: []Release{release, {Version: "v0.2.4", Security: true}}},
			entity.RequirementError, "Security update: v0.2.10 is out", "fixes security issues"},
	} {
		got := CheckEngineUpdates(func() EngineUpdateStatus { return c.st })(context.Background())
		if len(got) != 1 {
			t.Fatalf("%s: %d lines", c.name, len(got))
		}
		r := got[0]
		if r.Severity != c.severity || !strings.Contains(r.Value, c.value) || !strings.Contains(r.Description, c.desc) || (c.desc == "" && r.Description != "") {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}
