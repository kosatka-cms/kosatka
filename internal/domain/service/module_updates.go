package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/module"

	"github.com/kosatka-cms/kosatka/internal/buildinfo"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// ModuleUpdatesJobName - the modules' update check's background job.
const ModuleUpdatesJobName = "module_updates"

// GoModuleSource - a Go module from outside the engine the binary has:
// what of it the site has (its modules, its file storages) and the
// version built in.
type GoModuleSource struct {
	// Path - its module path; Version - the version built in (a release
	// or a pseudo-version: a commit).
	Path, Version string
	// Local - replaced by a directory: no version, not checked.
	Local bool
	// Uses - what the site has of it.
	Uses []GoModuleUse
}

// ModuleUpdate - the update check of one Go module.
type ModuleUpdate struct {
	Path    string
	Uses    []GoModuleUse
	Current string
	// Skipped - why it isn't checked ("" - it is): SkippedLocal,
	// SkippedPrivate, SkippedNotFound.
	Skipped string
	// Err - its last check's failure ("" - none).
	Err string
	// Newer - the releases newer than Current, the newest first.
	Newer []Release
}

// Why a module isn't checked.
const (
	// SkippedLocal - replaced by a directory: a local copy.
	SkippedLocal = "local"
	// SkippedPrivate - GONOPROXY (GOPRIVATE) names it: its path isn't
	// sent to the proxy.
	SkippedPrivate = "private"
	// SkippedNotFound - the proxy doesn't have it (a private module).
	SkippedNotFound = "not_found"
)

// Available - a release newer than the built-in one is out.
func (u ModuleUpdate) Available() bool { return len(u.Newer) > 0 }

// Newest - the newest of the newer releases (zero - none).
func (u ModuleUpdate) Newest() Release {
	if len(u.Newer) == 0 {
		return Release{}
	}
	return u.Newer[0]
}

// Security - one of the newer releases fixes security issues.
func (u ModuleUpdate) Security() bool { return anySecurity(u.Newer) }

// ModuleUpdateStatus - what the modules' update check knows.
type ModuleUpdateStatus struct {
	// Off - no proxy's address in the config (module_updates_url).
	Off bool
	// Checked - the last check that read the versions (zero - none yet).
	Checked time.Time
	// Err - the last check's failure ("" - none).
	Err string
	// Modules - every Go module from outside the engine, by path.
	Modules []ModuleUpdate
}

// Available - the Go modules a newer release of is out.
func (s ModuleUpdateStatus) Available() []ModuleUpdate {
	var out []ModuleUpdate
	for _, m := range s.Modules {
		if m.Available() {
			out = append(out, m)
		}
	}
	return out
}

// Security - one of the modules' newer releases fixes security issues.
func (s ModuleUpdateStatus) Security() bool {
	return slices.ContainsFunc(s.Modules, func(m ModuleUpdate) bool { return m.Security() })
}

// For - the check of the Go module path (ok false - none).
func (s ModuleUpdateStatus) For(path string) (ModuleUpdate, bool) {
	for _, m := range s.Modules {
		if m.Path == path {
			return m, true
		}
	}
	return ModuleUpdate{}, false
}

// moduleState - what the check keeps of one Go module.
type moduleState struct {
	skipped string
	err     string
	etag    string
	// versions - its releases in the proxy (Version only).
	versions []Release
	// notes - its releases on GitHub by tag (URL, Published, Security);
	// notesETag - the list's.
	notes     map[string]Release
	notesETag string
	// announced - the newest release already logged as available.
	announced string
}

// ModuleUpdates - the modules' update check: a background job (Job)
// reads, once a day, the versions of each Go module from outside the
// engine from a Go module proxy (the config's module_updates_url; the
// tags, whoever hosts the module) and, when one is newer than the
// built-in, the notes of its releases on GitHub (the Security heading);
// Status compares them. The status report, the Overview and the Modules
// page read Status, never the network.
type ModuleUpdates struct {
	proxy     string
	githubAPI string
	sources   []GoModuleSource
	client    *http.Client
	logger    *slog.Logger
	now       func() time.Time
	sched     updateSchedule
	// private - GONOPROXY's patterns (GOPRIVATE's when unset).
	private string

	mu      sync.Mutex
	tried   time.Time
	checked time.Time
	err     string
	state   map[string]*moduleState
}

// NewModuleUpdates - the update check of the Go modules sources against
// the proxy at proxy ("" - off).
func NewModuleUpdates(proxy string, sources []GoModuleSource, logger *slog.Logger) *ModuleUpdates {
	if logger == nil {
		logger = slog.Default()
	}
	private := os.Getenv("GONOPROXY")
	if private == "" {
		private = os.Getenv("GOPRIVATE")
	}
	u := &ModuleUpdates{proxy: strings.TrimRight(proxy, "/"), githubAPI: "https://api.github.com",
		sources: sources, logger: logger, now: time.Now, private: private,
		client: &http.Client{Timeout: updateCheckTimeout}, state: map[string]*moduleState{}}
	u.sched = updateSchedule{started: u.now()}
	for _, s := range sources {
		st := &moduleState{}
		switch {
		case s.Local || s.Version == "":
			st.skipped = SkippedLocal
		case module.MatchPrefixPatterns(private, s.Path):
			st.skipped = SkippedPrivate
		}
		u.state[s.Path] = st
	}
	return u
}

// GoModuleUse - something of the site from a Go module: a module (Name
// - its label) or a file storage (its name).
type GoModuleUse struct {
	// Path - the Go module ("" - unknown: left out).
	Path    string
	Name    string
	Storage bool
}

// ModuleSources - the Go modules from outside the engine the binary has
// things from, by path, with the names of what it has of each; the
// engine's and the site's own package's are left out (no release of
// their own).
func ModuleSources(uses []GoModuleUse) []GoModuleSource {
	byPath := map[string]*GoModuleSource{}
	var out []*GoModuleSource
	for _, m := range uses {
		if m.Path == "" || m.Path == buildinfo.EngineModule {
			continue
		}
		src, ok := byPath[m.Path]
		if !ok {
			gm := buildinfo.Module(m.Path)
			if gm.Path == "" || gm.Main {
				continue
			}
			src = &GoModuleSource{Path: gm.Path, Version: gm.Version, Local: gm.Local}
			byPath[m.Path] = src
			out = append(out, src)
		}
		src.Uses = append(src.Uses, m)
	}
	res := make([]GoModuleSource, 0, len(out))
	for _, s := range out {
		res = append(res, *s)
	}
	slices.SortFunc(res, func(a, b GoModuleSource) int { return strings.Compare(a.Path, b.Path) })
	return res
}

// Enabled - whether the check runs: a proxy's address and a module to
// check.
func (u *ModuleUpdates) Enabled() bool {
	if u == nil || u.proxy == "" {
		return false
	}
	for _, st := range u.state {
		if st.skipped == "" {
			return true
		}
	}
	return false
}

// Status - what the last check found (no request).
func (u *ModuleUpdates) Status() ModuleUpdateStatus {
	if u == nil {
		return ModuleUpdateStatus{Off: true}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	st := ModuleUpdateStatus{Off: u.proxy == "", Checked: u.checked, Err: u.err}
	for _, s := range u.sources {
		ms := u.state[s.Path]
		m := ModuleUpdate{Path: s.Path, Uses: s.Uses, Current: s.Version, Skipped: ms.skipped, Err: ms.err}
		if ms.skipped == "" {
			m.Newer = u.withNotes(s, ms, newerReleases(ms.versions, s.Version))
		}
		st.Modules = append(st.Modules, m)
	}
	return st
}

// withNotes - releases with what GitHub has of them (their page, the
// Security heading); one it doesn't have links to the changes since
// the built-in version.
func (u *ModuleUpdates) withNotes(s GoModuleSource, ms *moduleState, releases []Release) []Release {
	host, owner, repo, known := buildinfo.Repository(s.Path)
	out := make([]Release, 0, len(releases))
	for _, r := range releases {
		if n, ok := ms.notes[r.Version]; ok {
			r = n
		} else if known && host == "github.com" {
			r.URL = "https://github.com/" + owner + "/" + repo + "/compare/" + compareBase(s.Version) + "..." + r.Version
		}
		out = append(out, r)
	}
	return out
}

// compareBase - what a comparison on GitHub starts from for the version
// v: the tag, or a pseudo-version's commit.
func compareBase(v string) string {
	if module.IsPseudoVersion(v) {
		if rev, err := module.PseudoVersionRev(v); err == nil {
			return rev
		}
	}
	return v
}

// Job - the background job: every minute it looks whether a check is
// due (the first a minute after the start, then once a day, an hour
// after a failure) and runs it.
func (u *ModuleUpdates) Job() Job {
	return Job{Name: ModuleUpdatesJobName, Every: SchedulerTick, Run: func(ctx context.Context) error {
		if !u.due() {
			return nil
		}
		// A failure is in Status and logged once (Check).
		_ = u.Check(ctx)
		return nil
	}}
}

// due - whether a check is due now.
func (u *ModuleUpdates) due() bool {
	if !u.Enabled() {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sched.due(u.now(), u.tried, u.err != "")
}

// Check reads the versions of each module now, and the notes of those
// with a newer release. A module the proxy doesn't have is left out from
// then on; a failure of one is the check's (tried again in an hour),
// logged the first time after a success.
func (u *ModuleUpdates) Check(ctx context.Context) error {
	if !u.Enabled() {
		return errors.New("the modules' update check is off")
	}
	var errs []string
	for _, s := range u.sources {
		u.mu.Lock()
		ms := u.state[s.Path]
		skip, etag, notesETag := ms.skipped != "", ms.etag, ms.notesETag
		u.mu.Unlock()
		if skip {
			continue
		}
		versions, newETag, err := u.fetchVersions(ctx, s.Path, etag)
		if errors.Is(err, errNotFound) {
			u.mu.Lock()
			ms.skipped, ms.err = SkippedNotFound, ""
			u.mu.Unlock()
			continue
		}
		var notes map[string]Release
		var newNotesETag string
		if err == nil {
			known := versions
			if known == nil {
				u.mu.Lock()
				known = ms.versions
				u.mu.Unlock()
			}
			if host, owner, repo, ok := buildinfo.Repository(s.Path); ok && host == "github.com" && len(newerReleases(known, s.Version)) > 0 {
				url := u.githubAPI + "/repos/" + owner + "/" + repo + "/releases?per_page=30"
				var releases []Release
				releases, newNotesETag, err = fetchGitHubReleases(ctx, u.client, url, notesETag)
				if err == nil && releases != nil {
					notes = map[string]Release{}
					for _, r := range releases {
						notes[r.Version] = r
					}
				}
			}
		}
		u.mu.Lock()
		if err != nil {
			ms.err = err.Error()
			errs = append(errs, s.Path+": "+err.Error())
		} else {
			ms.err = ""
			if versions != nil {
				ms.versions, ms.etag = versions, newETag
			}
			if notes != nil {
				ms.notes, ms.notesETag = notes, newNotesETag
			}
			if newer := newerReleases(ms.versions, s.Version); len(newer) > 0 && ms.announced != newer[0].Version {
				ms.announced = newer[0].Version
				u.logger.Info("a newer release of a module is out", "module", s.Path, "running", s.Version, "latest", newer[0].Version)
			}
		}
		u.mu.Unlock()
	}
	now := u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.tried = now
	if len(errs) > 0 {
		err := errors.New(strings.Join(errs, "; "))
		if u.err == "" {
			u.logger.Warn("the modules' update check failed", "proxy", u.proxy, "error", err)
		}
		u.err = err.Error()
		return err
	}
	u.err, u.checked = "", now
	return nil
}

// fetchVersions reads the module's releases from the proxy (its
// /@v/list) and the list's ETag; nil - unchanged since etag.
func (u *ModuleUpdates) fetchVersions(ctx context.Context, path, etag string) ([]Release, string, error) {
	escaped, err := module.EscapePath(path)
	if err != nil {
		return nil, "", fmt.Errorf("module path %q: %w", path, err)
	}
	b, newETag, err := fetchUpdateList(ctx, u.client, u.proxy+"/"+escaped+"/@v/list", etag, nil)
	if err != nil || b == nil {
		return nil, newETag, err
	}
	return parseProxyVersions(string(b)), newETag, nil
}

// parseProxyVersions - the releases in a proxy's version list (one per
// line), the newest first: pre-releases and what isn't a version left
// out.
func parseProxyVersions(list string) []Release {
	out := []Release{}
	for _, line := range strings.Split(list, "\n") {
		// A line may say more after the version (the protocol allows it).
		v, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if isRelease(v) && !slices.ContainsFunc(out, func(r Release) bool { return r.Version == v }) {
			out = append(out, Release{Version: v})
		}
	}
	sortReleases(out)
	return out
}

// Names - what the site has of the Go module, as the pages name it:
// the modules' labels, "s3 (file storage)".
func (u ModuleUpdate) Names(ctx context.Context) string {
	names := make([]string, 0, len(u.Uses))
	for _, use := range u.Uses {
		if use.Storage {
			names = append(names, i18n.T(ctx, "@name (file storage)", "@name", use.Name))
		} else {
			names = append(names, i18n.T(ctx, use.Name))
		}
	}
	return strings.Join(names, ", ")
}

// CheckModuleUpdates - the status report's line of the modules' update
// check (none without modules from outside the engine): a warning while
// a newer release of one is out, an error when one of those fixes
// security issues. Its description is HTML: the values escaped.
func CheckModuleUpdates(status func() ModuleUpdateStatus) StatusCheck {
	return func(ctx context.Context) []entity.Requirement {
		st := status()
		if len(st.Modules) == 0 {
			return nil
		}
		r := entity.Requirement{Title: i18n.T(ctx, "Module updates")}
		var skipped []string
		checked := 0
		for _, m := range st.Modules {
			switch m.Skipped {
			case "":
				checked++
			case SkippedLocal:
				skipped = append(skipped, i18n.T(ctx, "@names - a local copy, not checked.", "@names", html.EscapeString(m.Names(ctx))))
			case SkippedPrivate:
				skipped = append(skipped, i18n.T(ctx, "@names - GONOPROXY or GOPRIVATE names it, not checked.", "@names", html.EscapeString(m.Names(ctx))))
			case SkippedNotFound:
				skipped = append(skipped, i18n.T(ctx, "@names - not in the module proxy (a private module?), not checked.", "@names", html.EscapeString(m.Names(ctx))))
			}
		}
		var parts []string
		available := st.Available()
		switch {
		case st.Off:
			r.Value = i18n.T(ctx, "Off")
			r.Description = i18n.T(ctx, "The check is off in the config (module_updates_url).")
			return []entity.Requirement{r}
		case len(available) > 0:
			r.Severity = entity.RequirementWarning
			if st.Security() {
				r.Severity = entity.RequirementError
			}
			r.Value = i18n.Plural(ctx, len(available), "A newer release of 1 module is out", "Newer releases of @count modules are out")
			for _, m := range available {
				latest := m.Newest()
				line := i18n.T(ctx, "@names (@path): @latest is out, this site has @current.", "@names", html.EscapeString(m.Names(ctx)), "@path", html.EscapeString(m.Path), "@latest", html.EscapeString(latest.Version), "@current", html.EscapeString(m.Current))
				if m.Security() {
					line = i18n.T(ctx, "@names (@path): @latest is out, this site has @current - a security update.", "@names", html.EscapeString(m.Names(ctx)), "@path", html.EscapeString(m.Path), "@latest", html.EscapeString(latest.Version), "@current", html.EscapeString(m.Current))
				}
				if latest.URL != "" {
					line += " " + i18n.T(ctx, "<a href=\":url\" target=\"_blank\" rel=\"noopener\">What's new</a>.", ":url", html.EscapeString(latest.URL))
				}
				parts = append(parts, line)
			}
			if st.Security() {
				parts = append(parts, i18n.T(ctx, "Security updates fix security issues: install them soon."))
			}
			latest := available[0]
			parts = append(parts, i18n.T(ctx, "To update one, run <code>app module add @module</code> in the site's own package, then rebuild the binary and deploy it.", "@module", html.EscapeString(latest.Path+"@"+latest.Newest().Version)))
		case !st.Checked.IsZero():
			r.Value = i18n.T(ctx, "Up to date")
			parts = append(parts, i18n.Plural(ctx, checked, "1 module checked: the latest release.", "@count modules checked: the latest releases."))
			if st.Err != "" {
				parts = append(parts, i18n.T(ctx, "The last check failed (@error): this is what the one before found.", "@error", html.EscapeString(st.Err)))
			}
		case checked == 0:
			r.Value = i18n.T(ctx, "Not checked")
		case st.Err != "":
			r.Value = i18n.T(ctx, "Couldn't check")
			parts = append(parts, i18n.T(ctx, "The versions couldn't be read: @error. The check is tried again in an hour.", "@error", html.EscapeString(st.Err)))
		default:
			r.Value = i18n.T(ctx, "Not checked yet")
			parts = append(parts, i18n.T(ctx, "The first check runs a minute after the start, then once a day."))
		}
		r.Description = strings.Join(append(parts, skipped...), "<br>")
		return []entity.Requirement{r}
	}
}

// ModuleSourceOf - where the module m is from: its Go module, the
// version built in, a newer release the update check found (st).
func ModuleSourceOf(m entity.Module, st ModuleUpdateStatus) entity.ModuleSource {
	if !m.External {
		return entity.ModuleSource{}
	}
	src := entity.ModuleSource{External: true}
	gm := buildinfo.Module(m.GoModule)
	if gm.Path == "" {
		return src
	}
	src.Path, src.Repository = gm.Path, gm.RepositoryURL()
	src.Release, src.Commit, src.CommitTime = gm.Release(), gm.ShortCommit(), gm.CommitTime()
	src.Local, src.Site = gm.Local, gm.Main
	if u, ok := st.For(gm.Path); ok && u.Available() {
		src.Latest, src.LatestURL, src.Security = u.Newest().Version, u.Newest().URL, u.Security()
	}
	return src
}
