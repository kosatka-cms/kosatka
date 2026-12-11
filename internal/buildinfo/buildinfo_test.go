package buildinfo

import (
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

func TestGet(t *testing.T) {
	i := Get()
	if i.GoVersion != runtime.Version() {
		t.Errorf("Go version %q", i.GoVersion)
	}
	if (Info{Commit: "0123456789abcdef"}).ShortCommit() != "01234567" || (Info{Commit: "abc"}).ShortCommit() != "abc" {
		t.Error("ShortCommit")
	}
}

// vcs - the build settings Go records for a git checkout.
func vcs(commit, at string, modified bool) []debug.BuildSetting {
	m := "false"
	if modified {
		m = "true"
	}
	return []debug.BuildSetting{{Key: "vcs.revision", Value: commit}, {Key: "vcs.time", Value: at}, {Key: "vcs.modified", Value: m}}
}

// TestFromBuild - the engine's own binary: its commit Go recorded; a
// site's own binary: the site's module and commit, the engine's version
// from the dependency - a release's tag, or a commit's pseudo-version
// with the commit and its time; an engine replaced by a tree: only the
// build's version.
func TestFromBuild(t *testing.T) {
	engine := &debug.BuildInfo{Main: debug.Module{Path: EngineModule}, Settings: vcs("0123456789abcdef0123456789abcdef01234567", "2026-11-07T10:00:00Z", true)}
	i := fromBuild(engine, "v0.1.2", "false")
	if i.Version != "v0.1.2" || i.ShortCommit() != "01234567" || i.Time.IsZero() || i.Modified || i.Site.Module != "" {
		t.Errorf("the engine's binary: %+v", i)
	}

	site := func(engineVersion string, replace *debug.Module) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main:     debug.Module{Path: "example.com/site"},
			Settings: vcs("fedcba9876543210fedcba9876543210fedcba98", "2026-11-07T12:00:00Z", false),
			Deps:     []*debug.Module{{Path: "example.com/other", Version: "v1.0.0"}, {Path: EngineModule, Version: engineVersion, Replace: replace}},
		}
	}
	i = fromBuild(site("v0.1.2", nil), "", "")
	if i.Version != "v0.1.2" || i.Commit != "" || i.ReleaseURL() != "https://github.com/kosatka-cms/kosatka/releases/tag/v0.1.2" {
		t.Errorf("a site on a release: %+v", i)
	}
	if i.Site.Module != "example.com/site" || i.Site.ShortCommit() != "fedcba98" || i.Site.Time.IsZero() {
		t.Errorf("the site's build: %+v", i.Site)
	}

	i = fromBuild(site("v0.1.3-0.20261107132919-a147fac63fe0", nil), "", "")
	want := time.Date(2026, 11, 7, 13, 29, 19, 0, time.UTC)
	if i.Version != "" || i.Commit != "a147fac63fe0" || !i.Time.Equal(want) || i.ReleaseURL() != "" {
		t.Errorf("a site on a commit: %+v", i)
	}

	i = fromBuild(site("v0.0.0", &debug.Module{Path: "../"}), "v0.1.2", "false")
	if i.Version != "v0.1.2" || i.Commit != "" || i.Site.Modified {
		t.Errorf("a site on an engine tree: %+v", i)
	}

	if (Info{Version: "v1.2.0-3-g1a2b3c4d"}).ReleaseURL() != "" || (Info{}).ReleaseURL() != "" {
		t.Error("ReleaseURL of a build past a tag or of none")
	}
}

// TestRelease - the release a build is of: a tag, a git describe past
// one, a pre-release; none for a build without a version.
func TestRelease(t *testing.T) {
	for version, want := range map[string]string{
		"v1.2.0":             "v1.2.0",
		"v1.2.0-3-g1a2b3c4d": "v1.2.0",
		"v1.3.0-rc.1":        "v1.3.0-rc.1",
		"v1.3.0-rc.1-2-gabc": "v1.3.0-rc.1",
		"":                   "",
		"devel":              "",
		"v1.2":               "",
		"v1.2.0+meta":        "",
	} {
		if got := (Info{Version: version}).Release(); got != want {
			t.Errorf("Release of %q = %q, want %q", version, got, want)
		}
	}
}

// TestModuleOf - a symbol's Go module: the longest path it is in (a
// path, then "/" or "."), the version taken, a local copy, the main
// module; none for a path that only starts the same.
func TestModuleOf(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Path: "example.com/site"},
		Deps: []*debug.Module{
			{Path: EngineModule, Version: "v0.2.3"},
			{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.2"},
			{Path: "github.com/you/kosatka-module-notes/extra", Version: "v1.0.0"},
			{Path: "github.com/you/kosatka-module-wip", Version: "v0.0.0-00010101000000-000000000000", Replace: &debug.Module{Path: "../wip"}},
			{Path: "github.com/you/kosatka-module-fork", Version: "v0.1.0", Replace: &debug.Module{Path: "github.com/me/fork", Version: "v0.1.1"}},
		},
	}
	for _, c := range []struct {
		symbol string
		want   GoModule
	}{
		{"github.com/you/kosatka-module-notes.init.0", GoModule{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.2"}},
		{"github.com/you/kosatka-module-notes/internal/store.(*Store).Get", GoModule{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.2"}},
		{"github.com/you/kosatka-module-notes/extra.Wire", GoModule{Path: "github.com/you/kosatka-module-notes/extra", Version: "v1.0.0"}},
		{"github.com/you/kosatka-module-notes", GoModule{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.2"}},
		{"github.com/you/kosatka-module-wip.init.0", GoModule{Path: "github.com/you/kosatka-module-wip", Local: true}},
		{"github.com/you/kosatka-module-fork.init.0", GoModule{Path: "github.com/you/kosatka-module-fork", Version: "v0.1.1"}},
		{"example.com/site.init.0", GoModule{Path: "example.com/site", Main: true}},
		{EngineModule + "/modulekit.Register", GoModule{Path: EngineModule, Version: "v0.2.3"}},
		{"github.com/you/kosatka-module-notesextra.init.0", GoModule{}},
		{"main.main", GoModule{}},
	} {
		if got := moduleOf(bi, c.symbol); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.symbol, got, c.want)
		}
	}
	if got := moduleOf(nil, "x"); got != (GoModule{}) {
		t.Errorf("no build info: %+v", got)
	}
}

// TestGoModuleVersion - a release, a commit without one (its commit and
// time), a pre-release; the repository's page of a known host.
func TestGoModuleVersion(t *testing.T) {
	rel := GoModule{Path: "github.com/you/kosatka-module-notes", Version: "v0.1.2"}
	if rel.Release() != "v0.1.2" || rel.ShortCommit() != "" || !rel.CommitTime().IsZero() {
		t.Errorf("release: %q %q %v", rel.Release(), rel.ShortCommit(), rel.CommitTime())
	}
	pseudo := GoModule{Version: "v0.1.3-0.20261111222501-045f66eb42bc"}
	if pseudo.Release() != "" || pseudo.ShortCommit() != "045f66eb" || !pseudo.CommitTime().Equal(time.Date(2026, 11, 11, 22, 25, 1, 0, time.UTC)) {
		t.Errorf("pseudo-version: %q %q %v", pseudo.Release(), pseudo.ShortCommit(), pseudo.CommitTime())
	}
	if (GoModule{Version: "v1.0.0-rc.1"}).Release() != "v1.0.0-rc.1" {
		t.Error("a tagged pre-release is the version built in")
	}
	if (GoModule{Local: true}).Release() != "" {
		t.Error("a local copy has no release")
	}
	for path, want := range map[string]string{
		"github.com/you/kosatka-module-notes":    "https://github.com/you/kosatka-module-notes",
		"github.com/you/kosatka-module-notes/v2": "https://github.com/you/kosatka-module-notes",
		"gitlab.com/you/notes":                   "https://gitlab.com/you/notes",
		"github.com/you/repo/subdir":             "",
		"example.com/you/notes":                  "",
		"github.com/you":                         "",
	} {
		if got := (GoModule{Path: path}).RepositoryURL(); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
