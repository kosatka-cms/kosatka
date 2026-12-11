// Package buildinfo - what the running binary is: the engine's release,
// the commit and time it was built from (recorded by the Go toolchain from
// git, debug.ReadBuildInfo), the Go version; for a site's own binary (its
// main calls kosatka.Main) - the engine as its dependency and the site's
// module.
package buildinfo

import (
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// EngineModule - the engine's module path.
const EngineModule = "github.com/kosatka-cms/kosatka"

// Version - the engine's release, set at build time from the git tags:
// by the release workflow (the tag), the Dockerfile and
// scripts/build_linux_release.sh (git describe: "v1.2.0" on a tagged
// commit, "v1.2.0-3-g1a2b3c4d" three commits after it); empty - a plain
// go build, or no release tag yet (a site's own binary then takes the
// engine's version from its dependency).
var Version string

// TreeModified - "true"/"false": whether what goes to production had
// uncommitted changes, set by scripts/build_linux_release.sh
// (-ldflags "-X …/buildinfo.TreeModified=false"); over Go's vcs.modified,
// which any untracked file in the working copy sets. Empty - Go's.
var TreeModified string

// Info - the running binary.
type Info struct {
	// Version - the engine's release; Commit, Time - the engine's commit
	// and its time ("", zero - unknown: a release taken as a dependency
	// has its tag only, see ReleaseURL).
	Version   string
	Commit    string
	Time      time.Time
	Modified  bool
	GoVersion string
	// Site - the site's own binary the engine is built into (its module
	// and the commit it was built from); a zero Site - the engine's own.
	Site Site
}

// Site - a site's own binary: its main module (kosatka.Main with the
// modules from outside the engine) and the git commit Go recorded for it.
type Site struct {
	Module   string
	Commit   string
	Time     time.Time
	Modified bool
}

var (
	once sync.Once
	info Info
)

// Get - the running binary's info (read once).
func Get() Info {
	once.Do(func() {
		bi, _ := debug.ReadBuildInfo()
		info = fromBuild(bi, Version, TreeModified)
	})
	return info
}

// fromBuild - the info of a binary built as bi (nil - unknown) with the
// version and treeModified its build set.
func fromBuild(bi *debug.BuildInfo, version, treeModified string) Info {
	i := Info{Version: version, GoVersion: runtime.Version()}
	if bi == nil {
		return i
	}
	// Go records the main module's commit: the engine's own binary's, or
	// a site's binary's.
	var commit string
	var at time.Time
	var modified bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.time":
			at, _ = time.Parse(time.RFC3339, s.Value)
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if treeModified != "" {
		modified = treeModified == "true"
	}
	if bi.Main.Path == "" || bi.Main.Path == EngineModule {
		i.Commit, i.Time, i.Modified = commit, at, modified
		return i
	}
	i.Site = Site{Module: bi.Main.Path, Commit: commit, Time: at, Modified: modified}
	for _, d := range bi.Deps {
		if d.Path != EngineModule {
			continue
		}
		// Replaced by a directory (an engine tree): its version says
		// nothing, the build's own Version does.
		if d.Replace != nil {
			break
		}
		if module.IsPseudoVersion(d.Version) {
			// A commit, not a release: the version holds the commit
			// and its time.
			i.Commit, _ = module.PseudoVersionRev(d.Version)
			i.Time, _ = module.PseudoVersionTime(d.Version)
		} else if i.Version == "" {
			i.Version = d.Version
		}
		break
	}
	return i
}

// ShortCommit - the commit's first 8 characters ("" - unknown).
func (i Info) ShortCommit() string {
	return short(i.Commit)
}

// ShortCommit - the site's commit's first 8 characters ("" - unknown).
func (s Site) ShortCommit() string {
	return short(s.Commit)
}

func short(commit string) string {
	if len(commit) > 8 {
		return commit[:8]
	}
	return commit
}

// describeRe - git describe's part after the tag: the commits past it
// and the commit ("-3-g1a2b3c4d").
var describeRe = regexp.MustCompile(`-[0-9]+-g[0-9a-f]+$`)

// Release - the engine's release the build is of: Version less git
// describe's commits past the tag ("v1.2.0-3-g1a2b3c4d" - "v1.2.0"; a
// pre-release, "v1.3.0-rc.1", stays one); "" - not a release build
// (no Version, or not a version).
func (i Info) Release() string {
	v := describeRe.ReplaceAllString(i.Version, "")
	// Canonical: valid, all three numbers, no build metadata.
	if v == "" || semver.Canonical(v) != v {
		return ""
	}
	return v
}

// ReleaseURL - the page of the engine's release Version ("" - Version
// isn't a release: empty, or a git describe past a tag).
func (i Info) ReleaseURL() string {
	if !semver.IsValid(i.Version) || semver.Prerelease(i.Version) != "" || semver.Build(i.Version) != "" {
		return ""
	}
	return "https://" + EngineModule + "/releases/tag/" + i.Version
}

// GoModule - a Go module the binary was built with: one of its
// dependencies (a module or file storage from outside the engine), or its
// main module.
type GoModule struct {
	// Path - its module path ("" - unknown: not in the build).
	Path string
	// Version - the version the build took: a release ("v0.1.0") or a
	// pseudo-version (a commit without a release); "" - Local or Main.
	Version string
	// Local - replaced by a directory (go.mod's replace … => ../dir).
	Local bool
	// Main - the binary's main module (a site's own package).
	Main bool
}

// Release - the release the build took ("" - a commit, a local copy).
func (m GoModule) Release() string {
	if module.IsPseudoVersion(m.Version) || semver.Canonical(m.Version) != m.Version {
		return ""
	}
	return m.Version
}

// ShortCommit - the commit of a pseudo-version, its first 8 characters
// ("" - a release, a local copy).
func (m GoModule) ShortCommit() string {
	if !module.IsPseudoVersion(m.Version) {
		return ""
	}
	rev, _ := module.PseudoVersionRev(m.Version)
	return short(rev)
}

// CommitTime - the time of a pseudo-version's commit (zero - none).
func (m GoModule) CommitTime() time.Time {
	if !module.IsPseudoVersion(m.Version) {
		return time.Time{}
	}
	t, _ := module.PseudoVersionTime(m.Version)
	return t
}

// Repository - the hosting a module path is on and the repository's
// owner and name: "github.com/you/kosatka-module-notes/v2" - "github.com",
// "you", "kosatka-module-notes" (ok false - a host not known, or a path
// that isn't a repository's root).
func Repository(path string) (host, owner, repo string, ok bool) {
	parts := strings.Split(path, "/")
	switch {
	case len(parts) == 3:
	case len(parts) == 4 && majorSuffixRe.MatchString(parts[3]):
	default:
		return "", "", "", false
	}
	switch parts[0] {
	case "github.com", "gitlab.com", "codeberg.org", "bitbucket.org":
		return parts[0], parts[1], parts[2], true
	}
	return "", "", "", false
}

// majorSuffixRe - a module path's major version ("v2").
var majorSuffixRe = regexp.MustCompile(`^v[2-9][0-9]*$`)

// RepositoryURL - the page of the module's repository ("" - a host not
// known).
func (m GoModule) RepositoryURL() string {
	host, owner, repo, ok := Repository(m.Path)
	if !ok {
		return ""
	}
	return "https://" + host + "/" + owner + "/" + repo
}

// ModuleOf - the Go module of the binary a symbol is from: a function's
// name as the runtime gives it ("github.com/you/kosatka-module-notes.init.0",
// ".../notes/internal.(*T).M"); zero - none of its modules.
func ModuleOf(symbol string) GoModule {
	bi, _ := debug.ReadBuildInfo()
	return moduleOf(bi, symbol)
}

// FuncModule - the Go module the function f is from (zero - unknown).
func FuncModule(f any) GoModule {
	v := reflect.ValueOf(f)
	if !v.IsValid() || v.Kind() != reflect.Func || v.IsNil() {
		return GoModule{}
	}
	fn := runtime.FuncForPC(v.Pointer())
	if fn == nil {
		return GoModule{}
	}
	return ModuleOf(fn.Name())
}

// Module - the Go module of path the binary was built with (zero - none).
func Module(path string) GoModule {
	bi, _ := debug.ReadBuildInfo()
	if bi == nil || path == "" {
		return GoModule{}
	}
	if m := moduleOf(bi, path); m.Path == path {
		return m
	}
	return GoModule{}
}

// moduleOf - the module of bi whose path is the longest one symbol is in
// (the path, then "/" or "." or nothing).
func moduleOf(bi *debug.BuildInfo, symbol string) GoModule {
	if bi == nil {
		return GoModule{}
	}
	var out GoModule
	in := func(path string) bool {
		if path == "" || !strings.HasPrefix(symbol, path) || len(path) <= len(out.Path) {
			return false
		}
		rest := symbol[len(path):]
		return rest == "" || rest[0] == '/' || rest[0] == '.'
	}
	if in(bi.Main.Path) {
		out = GoModule{Path: bi.Main.Path, Main: true}
	}
	for _, d := range bi.Deps {
		if !in(d.Path) {
			continue
		}
		out = GoModule{Path: d.Path, Version: d.Version}
		if d.Replace != nil {
			out.Version = d.Replace.Version
			out.Local = d.Replace.Version == ""
		}
	}
	return out
}
