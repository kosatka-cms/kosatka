package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The update check's timing: the first a minute after the start (a
// service restarted again and again doesn't ask each time), then once a
// day; a failed one is tried again in an hour.
const (
	engineUpdatesDelay    = time.Minute
	engineUpdatesInterval = 24 * time.Hour
	engineUpdatesRetry    = time.Hour
	engineUpdatesTimeout  = 10 * time.Second
	// maxEngineReleasesBytes - the most of the list read: 30 releases
	// with their notes are well under it.
	maxEngineReleasesBytes = 4 << 20
)

// EngineUpdatesJobName - the update check's background job.
const EngineUpdatesJobName = "engine_updates"

// securityHeadingRe - a "Security" heading in a release's notes
// ("## Security", "### Security fixes"): the release fixes security
// issues.
var securityHeadingRe = regexp.MustCompile(`(?im)^ {0,3}#{1,6}[ \t]+security\b`)

// EngineRelease - a release of the engine the update check read.
type EngineRelease struct {
	// Version - its tag, "v1.2.0".
	Version string
	// URL - its page, the notes ("" - none given, or not http(s)).
	URL       string
	Published time.Time
	// Security - its notes have a Security heading.
	Security bool
}

// EngineUpdateStatus - what the update check knows.
type EngineUpdateStatus struct {
	// Current - the running engine's release ("" - not a release build:
	// nothing to compare, no check).
	Current string
	// Off - no releases' address in the config (updates_url).
	Off bool
	// Checked - the last check that read the list (zero - none yet).
	Checked time.Time
	// Err - the last check's failure ("" - it read the list, or none ran).
	Err string
	// Latest - the newest release in the list (Version "" - none).
	Latest EngineRelease
	// Newer - the releases newer than Current, the newest first.
	Newer []EngineRelease
}

// Available - a release newer than the running one is out.
func (s EngineUpdateStatus) Available() bool { return len(s.Newer) > 0 }

// Newest - the newest of the newer releases (zero - none).
func (s EngineUpdateStatus) Newest() EngineRelease {
	if len(s.Newer) == 0 {
		return EngineRelease{}
	}
	return s.Newer[0]
}

// Security - one of the newer releases fixes security issues.
func (s EngineUpdateStatus) Security() bool {
	return slices.ContainsFunc(s.Newer, func(r EngineRelease) bool { return r.Security })
}

// EngineUpdates - the update check: a background job (Job) reads the
// engine's releases from a list in GitHub's format (the config's
// updates_url) once a day and keeps them; Status compares them with the
// running release. The status report and the Overview read Status, never
// the network.
type EngineUpdates struct {
	url     string
	current string
	client  *http.Client
	logger  *slog.Logger
	now     func() time.Time
	started time.Time

	mu       sync.Mutex
	tried    time.Time
	checked  time.Time
	err      string
	etag     string
	releases []EngineRelease
	// announced - the newest release already logged as available.
	announced string
}

// NewEngineUpdates - the update check of the running release current
// ("" - not a release build) against the list at url ("" - off).
func NewEngineUpdates(url, current string, logger *slog.Logger) *EngineUpdates {
	if logger == nil {
		logger = slog.Default()
	}
	u := &EngineUpdates{url: url, current: current, logger: logger, now: time.Now,
		client: &http.Client{Timeout: engineUpdatesTimeout}}
	u.started = u.now()
	return u
}

// Enabled - whether the check runs: a release build with a releases'
// address.
func (u *EngineUpdates) Enabled() bool {
	return u != nil && u.url != "" && u.current != ""
}

// Status - what the last check found (no request).
func (u *EngineUpdates) Status() EngineUpdateStatus {
	if u == nil {
		return EngineUpdateStatus{Off: true}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	st := EngineUpdateStatus{Current: u.current, Off: u.url == "", Checked: u.checked, Err: u.err}
	if len(u.releases) > 0 {
		st.Latest = u.releases[0]
	}
	if u.current != "" {
		for _, r := range u.releases {
			if semver.Compare(r.Version, u.current) > 0 {
				st.Newer = append(st.Newer, r)
			}
		}
	}
	return st
}

// Job - the background job: every minute it looks whether a check is
// due (the first a minute after the start, then once a day, an hour
// after a failure) and runs it.
func (u *EngineUpdates) Job() Job {
	return Job{Name: EngineUpdatesJobName, Every: SchedulerTick, Run: func(ctx context.Context) error {
		if !u.due() {
			return nil
		}
		// A failure is in Status and logged once (Check): not an error
		// of the job every hour while the network is down.
		_ = u.Check(ctx)
		return nil
	}}
}

// due - whether a check is due now.
func (u *EngineUpdates) due() bool {
	if !u.Enabled() {
		return false
	}
	now := u.now()
	if now.Sub(u.started) < engineUpdatesDelay {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.tried.IsZero():
		return true
	case u.err != "":
		return now.Sub(u.tried) >= engineUpdatesRetry
	default:
		return now.Sub(u.tried) >= engineUpdatesInterval
	}
}

// Check reads the list now. A list unchanged since the last read (its
// ETag) isn't read again. The first failure after a success is logged,
// and the first time a newer release is seen.
func (u *EngineUpdates) Check(ctx context.Context) error {
	if !u.Enabled() {
		return errors.New("the update check is off")
	}
	u.mu.Lock()
	etag := u.etag
	u.mu.Unlock()
	releases, newETag, err := u.fetch(ctx, etag)
	now := u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.tried = now
	if err != nil {
		if u.err == "" {
			u.logger.Warn("the engine's update check failed", "url", u.url, "error", err)
		}
		u.err = err.Error()
		return err
	}
	u.err, u.checked = "", now
	if releases != nil {
		u.releases, u.etag = releases, newETag
	}
	if len(u.releases) > 0 && semver.Compare(u.releases[0].Version, u.current) > 0 && u.announced != u.releases[0].Version {
		u.announced = u.releases[0].Version
		u.logger.Info("a newer engine release is out", "running", u.current, "latest", u.releases[0].Version, "url", u.releases[0].URL)
	}
	return nil
}

// githubRelease - a release as GitHub's API lists it (the fields read).
type githubRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Body        string    `json:"body"`
}

// fetch reads the list: its releases, the newest first, and its ETag;
// nil releases - unchanged since etag (304).
func (u *EngineUpdates) fetch(ctx context.Context, etag string) ([]EngineRelease, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	// GitHub's API wants a User-Agent; nothing about the site in it.
	req.Header.Set("User-Agent", "Kosatka")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		return nil, etag, nil
	default:
		return nil, "", fmt.Errorf("the releases' address answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxEngineReleasesBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > maxEngineReleasesBytes {
		return nil, "", fmt.Errorf("the releases' list is over %d bytes", maxEngineReleasesBytes)
	}
	releases, err := parseEngineReleases(b)
	if err != nil {
		return nil, "", err
	}
	return releases, resp.Header.Get("ETag"), nil
}

// parseEngineReleases - the published releases in a list in GitHub's
// format, the newest first: drafts, pre-releases and tags that aren't a
// version ("v1.2.0") left out.
func parseEngineReleases(b []byte) ([]EngineRelease, error) {
	var list []githubRelease
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("reading the releases' list: %w", err)
	}
	out := make([]EngineRelease, 0, len(list))
	for _, r := range list {
		if r.Draft || r.Prerelease || semver.Canonical(r.TagName) != r.TagName || semver.Prerelease(r.TagName) != "" {
			continue
		}
		rel := EngineRelease{Version: r.TagName, Published: r.PublishedAt, Security: securityHeadingRe.MatchString(r.Body)}
		if lower := strings.ToLower(r.HTMLURL); strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
			rel.URL = r.HTMLURL
		}
		out = append(out, rel)
	}
	slices.SortStableFunc(out, func(a, b EngineRelease) int { return semver.Compare(b.Version, a.Version) })
	return out, nil
}

// CheckEngineUpdates - the status report's line of the update check: a
// warning while a newer release is out, an error when one of the newer
// fixes security issues.
func CheckEngineUpdates(status func() EngineUpdateStatus) StatusCheck {
	return func(ctx context.Context) []entity.Requirement {
		st := status()
		r := entity.Requirement{Title: i18n.T(ctx, "Kosatka updates")}
		switch {
		case st.Current == "":
			r.Value = i18n.T(ctx, "Not checked")
			r.Description = i18n.T(ctx, "Not a release build: there is no version to compare.")
		case st.Off:
			r.Value = i18n.T(ctx, "Off")
			r.Description = i18n.T(ctx, "The check is off in the config (updates_url).")
		case st.Available():
			latest := st.Newest()
			if st.Security() {
				r.Severity = entity.RequirementError
				r.Value = i18n.T(ctx, "Security update: @latest is out (this site: @current)", "@latest", latest.Version, "@current", st.Current)
			} else {
				r.Severity = entity.RequirementWarning
				r.Value = i18n.T(ctx, "@latest is out (this site: @current)", "@latest", latest.Version, "@current", st.Current)
			}
			parts := []string{i18n.Plural(ctx, len(st.Newer), "1 release since this site's.", "@count releases since this site's.")}
			if st.Security() {
				parts = append(parts, i18n.T(ctx, "One of them fixes security issues: update soon."))
			}
			if latest.URL != "" {
				parts = append(parts, i18n.T(ctx, "<a href=\":url\" target=\"_blank\" rel=\"noopener\">The release notes</a> say how to update.", ":url", latest.URL))
			}
			r.Description = strings.Join(parts, " ")
		case st.Checked.IsZero() && st.Err != "":
			r.Value = i18n.T(ctx, "Couldn't check")
			r.Description = i18n.T(ctx, "The releases couldn't be read: @error. The check is tried again in an hour.", "@error", st.Err)
		case st.Checked.IsZero():
			r.Value = i18n.T(ctx, "Not checked yet")
			r.Description = i18n.T(ctx, "The first check runs a minute after the start, then once a day.")
		default:
			r.Value = i18n.T(ctx, "@current - the latest release", "@current", st.Current)
			if st.Err != "" {
				r.Description = i18n.T(ctx, "The last check failed (@error): this is what the one before found.", "@error", st.Err)
			}
		}
		return []entity.Requirement{r}
	}
}
