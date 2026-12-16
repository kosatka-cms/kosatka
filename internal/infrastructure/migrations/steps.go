package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	// The schema's defaults, hooks and interceptors (the components fields'
	// items left out of node queries) - with every core client.
	_ "github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/runtime"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
)

// Env - what a Go step works with.
//
// An install step (RegisterInstall) writes its starter rows with Client:
// the schema is the current one then, so the generated client fits it
// (names checked by the compiler, values sent as parameters). A data step
// (RegisterUpdate) runs on the schema as it was when the step was
// released, which the generated client doesn't describe - it uses SQL on
// DB, values only as parameters (? and Dialect.Rebind, or ent's
// dialect/sql builder); DDL and information_schema are SQL too.
type Env struct {
	DB      *sql.DB
	Dialect sqldialect.Dialect
	Client  *generated.Client
}

// env - the Env of the runner's database.
func (r Runner) env() Env {
	return Env{DB: r.DB, Dialect: r.Dialect, Client: generated.NewClient(generated.Driver(entsql.OpenDB(string(r.Dialect), r.DB)))}
}

// Update - a data step of a set: Go code
// for what a schema file can't do (moving or fixing data). Its Version
// shares the set's sequence with the schema files (a timestamp like
// 20261015120000, after the files it relies on) and is recorded the
// same way.
type Update struct {
	Version     string
	Description string
	Run         func(ctx context.Context, env Env) error
}

// InstallVersion - the schema_migrations version of a set's install step.
const InstallVersion = "install"

var (
	updates  = map[string][]Update{}
	installs = map[string]func(ctx context.Context, env Env) error{}
)

// RegisterUpdate adds a data step to a set (from an init function).
func RegisterUpdate(set string, u Update) {
	updates[set] = append(updates[set], u)
}

// RegisterInstall sets a set's install step: it runs once, after the set's tables are first created - the rows the
// module can't work without. One that failed runs again on the next run
// (it isn't recorded, nor are the set's data steps), so a set's install
// step is there from its first version: initial rows a set gets later are
// a data step (RegisterUpdate), the sites having it already need them.
func RegisterInstall(set string, run func(ctx context.Context, env Env) error) {
	installs[set] = run
}

// Step - one pending item of a set: a schema file or a data step.
type Step struct {
	Version     string
	Description string
	// Kind - "schema", "data", "install" or "mark" (a data step recorded
	// without running: a fresh install has no old data to update).
	Kind string
	file File
	run  func(ctx context.Context, env Env) error
}

// Plan - what Run would do for the set, in order. A set with nothing
// applied yet is installed: every schema file, then its install step,
// and its data steps are only recorded; so is one whose install failed
// (installUnfinished): its pending schema files, the install step, the
// marks. Otherwise the pending schema files and data steps run in
// version order. A set whose recorded migrations are of another history
// (an engine's before its files were squashed) is a *HistoryError.
func (r Runner) Plan(ctx context.Context, set string) ([]Step, error) {
	files, err := Files(r.Dialect, set)
	if err != nil {
		return nil, err
	}
	applied, err := r.Applied(ctx, set)
	if err != nil {
		return nil, err
	}
	if err := checkHistory(set, files, applied); err != nil {
		return nil, err
	}
	var steps []Step
	for _, f := range files {
		if !applied[f.Version] {
			steps = append(steps, Step{Version: f.Version, Description: f.Description, Kind: "schema", file: f})
		}
	}
	if len(applied) == 0 || installUnfinished(set, applied) {
		if run, ok := installs[set]; ok {
			steps = append(steps, Step{Version: InstallVersion, Description: "install", Kind: "install", run: run})
		}
		for _, u := range sortedUpdates(set) {
			steps = append(steps, Step{Version: u.Version, Description: u.Description, Kind: "mark"})
		}
		return steps, nil
	}
	for _, u := range sortedUpdates(set) {
		if !applied[u.Version] {
			steps = append(steps, Step{Version: u.Version, Description: u.Description, Kind: "data", run: u.Run})
		}
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Version < steps[j].Version })
	return steps, nil
}

// HistoryError - a set's migrations recorded in the database are of
// another history than the binary's: versions it has neither as files
// nor as steps (Unknown, sorted), and not its first file (Baseline) - the
// database was set up by an engine whose files of the set were squashed
// into a new baseline since. Running the binary's files on it would
// create its tables again.
type HistoryError struct {
	Set      string
	Unknown  []string
	Baseline string
}

func (e *HistoryError) Error() string {
	more := ""
	if n := len(e.Unknown) - 1; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return fmt.Sprintf("%s: the database's migrations are of another history: it has %s%s recorded, which this binary doesn't have, and not this binary's first one, %s - it was set up by an engine whose migrations were squashed since. "+
		"A database for trying the engine out: start again with an empty one (docker compose down -v); a site's database has to be moved to this history first", e.Set, e.Unknown[0], more, e.Baseline)
}

// checkHistory - a *HistoryError when the set's recorded versions
// (applied) include ones the binary doesn't know while its first file
// isn't recorded. Unknown versions after a recorded first file are a newer
// binary's (a site rolled back): no error.
func checkHistory(set string, files []File, applied map[string]bool) error {
	if len(files) == 0 || applied[files[0].Version] {
		return nil
	}
	known := map[string]bool{InstallVersion: true}
	for _, f := range files {
		known[f.Version] = true
	}
	for _, u := range updates[set] {
		known[u.Version] = true
	}
	var unknown []string
	for v := range applied {
		if !known[v] {
			unknown = append(unknown, v)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return &HistoryError{Set: set, Unknown: unknown, Baseline: files[0].Version + "_" + files[0].Description}
}

// changing - a schema statement's words that drop or change something;
// fkAction - a foreign key's ON DELETE/ON UPDATE action, which only
// looks like one.
var (
	changing = regexp.MustCompile(`\b(DROP|TRUNCATE|DELETE|RENAME|MODIFY|CHANGE)\b|\bALTER\s+COLUMN\b`)
	fkAction = regexp.MustCompile(`\bON\s+(DELETE|UPDATE)\s+(CASCADE|RESTRICT|SET\s+NULL|SET\s+DEFAULT|NO\s+ACTION)\b`)
)

// Additive reports whether the step leaves alone what an older binary
// still running uses: a schema file that only adds (no statement drops,
// truncates, deletes, renames or changes a column - its comments and its
// foreign keys' ON DELETE/ON UPDATE actions aside), or a Go step.
func (s Step) Additive() bool {
	if s.Kind != "schema" {
		return true
	}
	for _, stmt := range s.file.Stmts {
		if changing.MatchString(fkAction.ReplaceAllString(withoutComments(stmt), "")) {
			return false
		}
	}
	return true
}

// withoutComments - stmt without its comment lines ("-- Drop table …").
func withoutComments(stmt string) string {
	var code []string
	for _, line := range strings.Split(stmt, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			code = append(code, line)
		}
	}
	return strings.Join(code, "\n")
}

// The statements that delete data, the names in them quoted the MySQL way
// or PostgreSQL's, with a schema or without.
const sqlName = "(?:[`\"]?\\w+[`\"]?\\.)?[`\"]?(\\w+)[`\"]?"

var (
	dropsTable   = regexp.MustCompile(`(?i)\bDROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?` + sqlName)
	deletesRows  = regexp.MustCompile(`(?i)\b(?:TRUNCATE(?:\s+TABLE)?|DELETE\s+FROM)\s+` + sqlName)
	altersTable  = regexp.MustCompile(`(?i)\bALTER\s+TABLE\s+` + sqlName)
	dropsColumns = regexp.MustCompile(`(?i)\bDROP\s+COLUMN\s+(?:IF\s+EXISTS\s+)?` + sqlName)
)

// Deletes - the data a schema file deletes: "column nodes.subtitle",
// "table tags", "rows of tags"; none - it adds, or changes what is there
// (an index or a constraint dropped is no data). A Go step isn't looked
// into: none.
func (s Step) Deletes() []string {
	if s.Kind != "schema" {
		return nil
	}
	var out []string
	for _, stmt := range s.file.Stmts {
		code := withoutComments(stmt)
		for _, m := range dropsTable.FindAllStringSubmatch(code, -1) {
			out = append(out, "table "+m[1])
		}
		for _, m := range deletesRows.FindAllStringSubmatch(code, -1) {
			out = append(out, "rows of "+m[1])
		}
		if table := altersTable.FindStringSubmatch(code); table != nil {
			for _, m := range dropsColumns.FindAllStringSubmatch(code, -1) {
				out = append(out, "column "+table[1]+"."+m[1])
			}
		}
	}
	return out
}

// AdditivePrefix - steps (a set's plan, in order) up to the first that
// isn't Additive: what an older binary still running is fine with (run);
// stop - that first one, which with the steps after it waits for the
// restart (nil - every step is additive).
func AdditivePrefix(steps []Step) (run []Step, stop *Step) {
	for i := range steps {
		if !steps[i].Additive() {
			return steps[:i], &steps[i]
		}
	}
	return steps, nil
}

// BeforeRestart - the set's files (in order) a database of an earlier
// release has once "migrate -apply -additive" ran on a newer binary: the
// released ones, applied before, then the others up to the first that
// isn't Additive (AdditivePrefix). The newer binary starts on these, and
// what comes after waits for the restart, so it may only drop or change
// what the newer binary no longer reads (scripts/migrations_gen.sh
// -check makes sure: migrationsgen's checkRestart).
func BeforeRestart(files []File, released map[string]bool) []File {
	var out []File
	var pending []Step
	for _, f := range files {
		if released[f.Version] {
			out = append(out, f)
			continue
		}
		pending = append(pending, Step{Version: f.Version, Description: f.Description, Kind: "schema", file: f})
	}
	run, _ := AdditivePrefix(pending)
	for _, s := range run {
		out = append(out, s.file)
	}
	return out
}

// installUnfinished - whether the set's install stopped at its install
// step: the set has one, it isn't recorded, and neither is any data step
// (a fresh install records them after it).
func installUnfinished(set string, applied map[string]bool) bool {
	if _, ok := installs[set]; !ok || applied[InstallVersion] {
		return false
	}
	for _, u := range updates[set] {
		if applied[u.Version] {
			return false
		}
	}
	return true
}

// Run executes a planned step and records it.
func (r Runner) Run(ctx context.Context, set string, s Step) error {
	switch s.Kind {
	case "schema":
		return r.Apply(ctx, set, s.file)
	case "install", "data":
		if err := s.run(ctx, r.env()); err != nil {
			return fmt.Errorf("%s %s (%s): %w", set, s.Version, s.Description, err)
		}
	}
	return r.record(ctx, set, File{Version: s.Version, Description: s.Description})
}

// Install brings a set up to date - installs it when nothing of it is
// applied yet - and returns the steps run.
func (r Runner) Install(ctx context.Context, set string) ([]Step, error) {
	if err := r.EnsureTable(ctx); err != nil {
		return nil, err
	}
	steps, err := r.Plan(ctx, set)
	if err != nil {
		return nil, err
	}
	for i, s := range steps {
		if err := r.Run(ctx, set, s); err != nil {
			return steps[:i], err
		}
	}
	return steps, nil
}

// Installed - whether anything of the set is applied (its tables exist).
func (r Runner) Installed(ctx context.Context, set string) (bool, error) {
	if err := r.EnsureTable(ctx); err != nil {
		return false, err
	}
	applied, err := r.Applied(ctx, set)
	return len(applied) > 0, err
}

// NothingToInstall - whether the set has no schema files, install step or
// data steps: nothing of it is ever recorded, so Installed stays false. A
// module with such a set (its pages only) works once it's switched on.
func (r Runner) NothingToInstall(set string) (bool, error) {
	files, err := Files(r.Dialect, set)
	if err != nil {
		return false, err
	}
	return len(files) == 0 && installs[set] == nil && len(updates[set]) == 0, nil
}

func sortedUpdates(set string) []Update {
	us := append([]Update(nil), updates[set]...)
	sort.SliceStable(us, func(i, j int) bool { return us[i].Version < us[j].Version })
	return us
}
