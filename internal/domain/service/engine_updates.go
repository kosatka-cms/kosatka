package service

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// EngineUpdatesJobName - the update check's background job.
const EngineUpdatesJobName = "engine_updates"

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
	Latest Release
	// Newer - the releases newer than Current, the newest first.
	Newer []Release
}

// Available - a release newer than the running one is out.
func (s EngineUpdateStatus) Available() bool { return len(s.Newer) > 0 }

// Newest - the newest of the newer releases (zero - none).
func (s EngineUpdateStatus) Newest() Release {
	if len(s.Newer) == 0 {
		return Release{}
	}
	return s.Newer[0]
}

// Security - one of the newer releases fixes security issues.
func (s EngineUpdateStatus) Security() bool { return anySecurity(s.Newer) }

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
	sched   updateSchedule

	mu       sync.Mutex
	tried    time.Time
	checked  time.Time
	err      string
	etag     string
	releases []Release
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
		client: &http.Client{Timeout: updateCheckTimeout}}
	u.sched = updateSchedule{started: u.now()}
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
	st.Newer = newerReleases(u.releases, u.current)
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
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sched.due(u.now(), u.tried, u.err != "")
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
	releases, newETag, err := fetchGitHubReleases(ctx, u.client, u.url, etag)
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

// CheckEngineUpdates - the status report's line of the update check: a
// warning while a newer release is out, an error when one of the newer
// fixes security issues. Its description is HTML: the values escaped.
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
				parts = append(parts, i18n.T(ctx, "<a href=\":url\" target=\"_blank\" rel=\"noopener\">The release notes</a> say how to update.", ":url", html.EscapeString(latest.URL)))
			}
			r.Description = strings.Join(parts, " ")
		case st.Checked.IsZero() && st.Err != "":
			r.Value = i18n.T(ctx, "Couldn't check")
			r.Description = i18n.T(ctx, "The releases couldn't be read: @error. The check is tried again in an hour.", "@error", html.EscapeString(st.Err))
		case st.Checked.IsZero():
			r.Value = i18n.T(ctx, "Not checked yet")
			r.Description = i18n.T(ctx, "The first check runs a minute after the start, then once a day.")
		default:
			r.Value = i18n.T(ctx, "@current - the latest release", "@current", st.Current)
			if st.Err != "" {
				r.Description = i18n.T(ctx, "The last check failed (@error): this is what the one before found.", "@error", html.EscapeString(st.Err))
			}
		}
		return []entity.Requirement{r}
	}
}
