package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// What the update checks share (EngineUpdates, ModuleUpdates): their
// timing, a release, GitHub's list of releases.

// The update checks' timing: the first a minute after the start (a
// service restarted again and again doesn't ask each time), then once a
// day; a failed one is tried again in an hour.
const (
	updateCheckDelay    = time.Minute
	updateCheckInterval = 24 * time.Hour
	updateCheckRetry    = time.Hour
	updateCheckTimeout  = 10 * time.Second
	// maxUpdateListBytes - the most of a list read (30 releases with
	// their notes, a module's versions): well under it.
	maxUpdateListBytes = 4 << 20
)

// securityHeadingRe - a "Security" heading in a release's notes
// ("## Security", "### Security fixes"): the release fixes security
// issues.
var securityHeadingRe = regexp.MustCompile(`(?im)^ {0,3}#{1,6}[ \t]+security\b`)

// Release - a release the update check read: the engine's or a
// module's.
type Release struct {
	// Version - its tag, "v1.2.0".
	Version string
	// URL - its page, the notes ("" - none given, or not http(s)).
	URL       string
	Published time.Time
	// Security - its notes have a Security heading.
	Security bool
}

// newerReleases - those of releases newer than current, in their order
// (none for a current that isn't a version).
func newerReleases(releases []Release, current string) []Release {
	if !semver.IsValid(current) {
		return nil
	}
	var out []Release
	for _, r := range releases {
		if semver.Compare(r.Version, current) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// anySecurity - one of the releases fixes security issues.
func anySecurity(releases []Release) bool {
	return slices.ContainsFunc(releases, func(r Release) bool { return r.Security })
}

// updateSchedule - when a check is due: the first updateCheckDelay
// after started, then updateCheckInterval after the last one, or
// updateCheckRetry after a failed one.
type updateSchedule struct {
	started time.Time
}

// due - whether a check is due at now, the last tried then (zero -
// none), failed or not.
func (s updateSchedule) due(now, tried time.Time, failed bool) bool {
	switch {
	case now.Sub(s.started) < updateCheckDelay:
		return false
	case tried.IsZero():
		return true
	case failed:
		return now.Sub(tried) >= updateCheckRetry
	default:
		return now.Sub(tried) >= updateCheckInterval
	}
}

// errNotFound - the address answered 404 or 410 (a module the module
// proxy doesn't serve: a private one).
var errNotFound = fmt.Errorf("not found")

// fetchUpdateList GETs url: its body (at most maxUpdateListBytes) and
// ETag; a nil body - unchanged since etag (304). header - the request's
// headers besides the User-Agent ("Kosatka": nothing about the site).
func fetchUpdateList(ctx context.Context, client *http.Client, url, etag string, header map[string]string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", "Kosatka")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		return nil, etag, nil
	case http.StatusNotFound, http.StatusGone:
		return nil, "", fmt.Errorf("%s answered %s: %w", url, resp.Status, errNotFound)
	default:
		return nil, "", fmt.Errorf("%s answered %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateListBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > maxUpdateListBytes {
		return nil, "", fmt.Errorf("%s: over %d bytes", url, maxUpdateListBytes)
	}
	return b, resp.Header.Get("ETag"), nil
}

// githubHeader - the headers of a request to GitHub's API.
var githubHeader = map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}

// fetchGitHubReleases reads a list of releases in GitHub's format at url
// (parseGitHubReleases) and its ETag; nil releases - unchanged since
// etag.
func fetchGitHubReleases(ctx context.Context, client *http.Client, url, etag string) ([]Release, string, error) {
	b, newETag, err := fetchUpdateList(ctx, client, url, etag, githubHeader)
	if err != nil || b == nil {
		return nil, newETag, err
	}
	releases, err := parseGitHubReleases(b)
	if err != nil {
		return nil, "", err
	}
	return releases, newETag, nil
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

// parseGitHubReleases - the published releases in a list in GitHub's
// format, the newest first: drafts, pre-releases and tags that aren't a
// version ("v1.2.0") left out.
func parseGitHubReleases(b []byte) ([]Release, error) {
	var list []githubRelease
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("reading the releases' list: %w", err)
	}
	out := make([]Release, 0, len(list))
	for _, r := range list {
		if r.Draft || r.Prerelease || !isRelease(r.TagName) {
			continue
		}
		rel := Release{Version: r.TagName, Published: r.PublishedAt, Security: securityHeadingRe.MatchString(r.Body)}
		if lower := strings.ToLower(r.HTMLURL); strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
			rel.URL = r.HTMLURL
		}
		out = append(out, rel)
	}
	sortReleases(out)
	return out, nil
}

// isRelease - v is a release's version: "v1.2.0", not a pre-release.
func isRelease(v string) bool {
	return semver.IsValid(v) && semver.Canonical(v) == v && semver.Prerelease(v) == ""
}

// sortReleases orders releases the newest first, by version.
func sortReleases(releases []Release) {
	slices.SortStableFunc(releases, func(a, b Release) int { return semver.Compare(b.Version, a.Version) })
}
