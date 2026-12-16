package migrations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
)

// TestNothingToInstall - a set with no files and no steps has nothing to
// install; with an install step or a data step alone it has.
func TestNothingToInstall(t *testing.T) {
	const set = "nothing_to_install_test"
	t.Cleanup(func() { delete(installs, set); delete(updates, set) })
	r := Runner{Dialect: sqldialect.MySQL}
	check := func(of string, want bool) {
		t.Helper()
		if got, err := r.NothingToInstall(of); err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", of, got, err, want)
		}
	}
	check(CoreSet, false)
	check(set, true)
	RegisterInstall(set, func(context.Context, Env) error { return nil })
	check(set, false)
	delete(installs, set)
	RegisterUpdate(set, Update{Version: "20260101000000", Description: "a data step"})
	check(set, false)
}

// TestStepVersionsUnique - a data step's version is not a schema file's of
// its set (both are recorded in schema_migrations by version), in either
// database.
func TestStepVersionsUnique(t *testing.T) {
	for set, steps := range updates {
		for _, d := range []sqldialect.Dialect{sqldialect.MySQL, sqldialect.Postgres} {
			files, err := Files(d, set)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]string{}
			for _, f := range files {
				seen[f.Version] = "schema " + f.Description
			}
			for _, u := range steps {
				if prev, ok := seen[u.Version]; ok {
					t.Errorf("%s/%s: step %s has the version of %s (%s)", d, set, u.Description, prev, u.Version)
				}
				seen[u.Version] = "step " + u.Description
			}
		}
	}
}

// TestStepAdditive - a schema file that only adds is additive, its
// comments and foreign keys' actions aside; one dropping or changing a
// column isn't; Go steps are.
func TestStepAdditive(t *testing.T) {
	for _, tc := range []struct {
		stmts []string
		want  bool
	}{
		{[]string{"CREATE TABLE `a` (`id` int, CONSTRAINT `a_b` FOREIGN KEY (`b`) REFERENCES `b` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE)"}, true},
		{[]string{"-- Modify \"users\" table\nALTER TABLE `users` ADD COLUMN `session_version` bigint NOT NULL DEFAULT 0"}, true},
		{[]string{"ALTER TABLE `users` ADD COLUMN `deleted_at` timestamp NULL"}, true},
		{[]string{"ALTER TABLE `a` ADD COLUMN `x` int", "ALTER TABLE `comments` DROP COLUMN `name`"}, false},
		{[]string{"ALTER TABLE `t` MODIFY COLUMN `description` longtext NULL"}, false},
		{[]string{`ALTER TABLE "t" ALTER COLUMN "description" TYPE text`}, false},
		{[]string{"DELETE FROM `t`"}, false},
	} {
		if got := (Step{Kind: "schema", file: File{Stmts: tc.stmts}}).Additive(); got != tc.want {
			t.Errorf("%q: additive %v, want %v", tc.stmts, got, tc.want)
		}
	}
	for _, kind := range []string{"data", "install", "mark"} {
		if !(Step{Kind: kind}).Additive() {
			t.Errorf("a %s step isn't additive", kind)
		}
	}
	// Every set's baseline only adds.
	for _, set := range Sets() {
		for _, d := range []sqldialect.Dialect{sqldialect.MySQL, sqldialect.Postgres} {
			files, err := Files(d, set.Name)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				if f.Description == "baseline" && !(Step{Kind: "schema", file: f}).Additive() {
					t.Errorf("%s/%s: the baseline isn't additive", d, set.Name)
				}
			}
		}
	}
}

// TestStepDeletes - what a schema file deletes is named: tables, columns,
// rows; an index, a constraint or a NOT NULL dropped is no data, nor is
// what a comment or a foreign key's action says.
func TestStepDeletes(t *testing.T) {
	for _, tc := range []struct {
		stmts []string
		want  []string
	}{
		{[]string{"-- Modify \"types\" table\nALTER TABLE `types` DROP COLUMN `title_display`, ADD COLUMN `x` int, DROP COLUMN `alt_title`"}, []string{"column types.title_display", "column types.alt_title"}},
		{[]string{`ALTER TABLE "public"."types" DROP COLUMN "alt_title"`, `DROP TABLE "tags"`}, []string{"column types.alt_title", "table tags"}},
		{[]string{"DROP TABLE IF EXISTS `tags`", "TRUNCATE TABLE `notes`", "DELETE FROM `rows` WHERE `id` > 1"}, []string{"table tags", "rows of notes", "rows of rows"}},
		{[]string{"-- Drop index \"a\" from table: \"t\"\nDROP INDEX \"a\""}, nil},
		{[]string{"ALTER TABLE `t` DROP INDEX `a`, DROP FOREIGN KEY `t_b`, MODIFY COLUMN `c` longtext NULL"}, nil},
		{[]string{`ALTER TABLE "t" ALTER COLUMN "c" DROP NOT NULL, DROP CONSTRAINT "t_b"`}, nil},
		{[]string{"CREATE TABLE `a` (`deleted` int, CONSTRAINT `a_b` FOREIGN KEY (`b`) REFERENCES `b` (`id`) ON DELETE CASCADE)"}, nil},
	} {
		if got := (Step{Kind: "schema", file: File{Stmts: tc.stmts}}).Deletes(); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.stmts, got, tc.want)
		}
	}
	if got := (Step{Kind: "data"}).Deletes(); got != nil {
		t.Errorf("a data step: %q", got)
	}
	// The engine's own files: every one that deletes is told, in either
	// database the same.
	for _, set := range Sets() {
		deleted := map[sqldialect.Dialect]string{}
		for _, d := range []sqldialect.Dialect{sqldialect.MySQL, sqldialect.Postgres} {
			files, err := Files(d, set.Name)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				step := Step{Kind: "schema", file: f}
				got := step.Deletes()
				if sql := strings.ToUpper(strings.Join(f.Stmts, "\n")); (strings.Contains(sql, "DROP COLUMN") || strings.Contains(sql, "DROP TABLE")) != (len(got) > 0) {
					t.Errorf("%s/%s %s: deletes %q", d, set.Name, f.Description, got)
				}
				if len(got) > 0 && step.Additive() {
					t.Errorf("%s/%s %s: it deletes %q and is additive", d, set.Name, f.Description, got)
				}
				for _, g := range got {
					deleted[d] += f.Description + ": " + g + "\n"
				}
			}
		}
		if deleted[sqldialect.MySQL] != deleted[sqldialect.Postgres] {
			t.Errorf("%s: MySQL deletes\n%sPostgreSQL\n%s", set.Name, deleted[sqldialect.MySQL], deleted[sqldialect.Postgres])
		}
	}
}

// TestAdditivePrefix - the steps before the first schema file that drops
// or changes something run (data steps and adding files among them); it
// and the steps after it, adding ones too, wait.
func TestAdditivePrefix(t *testing.T) {
	adds := Step{Version: "2", Kind: "schema", file: File{Stmts: []string{"ALTER TABLE `a` ADD COLUMN `x` int"}}}
	drops := Step{Version: "3", Kind: "schema", file: File{Stmts: []string{"ALTER TABLE `a` DROP COLUMN `y`"}}}
	steps := []Step{{Version: "1", Kind: "data"}, adds, drops, {Version: "4", Kind: "data"}, adds}
	run, stop := AdditivePrefix(steps)
	if len(run) != 2 || run[0].Version != "1" || run[1].Version != "2" || stop == nil || stop.Version != "3" {
		t.Errorf("run %+v, stop %+v", run, stop)
	}
	if run, stop := AdditivePrefix([]Step{{Version: "1", Kind: "data"}, adds}); len(run) != 2 || stop != nil {
		t.Errorf("all additive: run %+v, stop %+v", run, stop)
	}
	if run, stop := AdditivePrefix(nil); len(run) != 0 || stop != nil {
		t.Errorf("none: run %+v, stop %+v", run, stop)
	}
}

// TestBeforeRestart - the released files, then the newer ones up to the
// first that drops or changes something: an adding file after it waits
// for the restart.
func TestBeforeRestart(t *testing.T) {
	file := func(v, stmt string) File { return File{Version: v, Description: "f" + v, Stmts: []string{stmt}} }
	files := []File{
		file("1", "CREATE TABLE `a` (`id` int)"),
		file("2", "ALTER TABLE `a` DROP COLUMN `old`"),
		file("3", "ALTER TABLE `a` ADD COLUMN `x` int"),
		file("4", "ALTER TABLE `a` MODIFY COLUMN `x` bigint"),
		file("5", "ALTER TABLE `a` ADD COLUMN `y` int"),
	}
	versions := func(fs []File) string {
		var v []string
		for _, f := range fs {
			v = append(v, f.Version)
		}
		return strings.Join(v, ",")
	}
	for name, tc := range map[string]struct {
		released map[string]bool
		want     string
	}{
		"after the release of 1-2":  {map[string]bool{"1": true, "2": true}, "1,2,3"},
		"after the release of 1":    {map[string]bool{"1": true}, "1"},
		"everything released":       {map[string]bool{"1": true, "2": true, "3": true, "4": true, "5": true}, "1,2,3,4,5"},
		"nothing released, 1 adds":  {map[string]bool{}, "1"},
		"released 1-4, 5 only adds": {map[string]bool{"1": true, "2": true, "3": true, "4": true}, "1,2,3,4,5"},
	} {
		if got := versions(BeforeRestart(files, tc.released)); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// TestCheckHistory - recorded versions the binary doesn't know, without
// its first file recorded, are another history (a database set up before
// the files were squashed): an error naming them and the first file; a
// database with the first file and newer unknown versions (rolled back),
// a fresh one, or one with known versions only is fine.
func TestCheckHistory(t *testing.T) {
	files := []File{{Version: "20261105193024", Description: "baseline"}, {Version: "20261106173341", Description: "mail_transport_settings"}}
	saved := updates["testset"]
	updates["testset"] = []Update{{Version: "20261106173400", Description: "data"}}
	t.Cleanup(func() { updates["testset"] = saved })
	for name, tc := range map[string]struct {
		applied map[string]bool
		unknown []string
	}{
		"fresh":                   {map[string]bool{}, nil},
		"current":                 {map[string]bool{"20261105193024": true, InstallVersion: true, "20261106173400": true}, nil},
		"a newer binary's":        {map[string]bool{"20261105193024": true, "20271201000000": true}, nil},
		"only the install step":   {map[string]bool{InstallVersion: true}, nil},
		"another history":         {map[string]bool{"20261102172620": true, "20261104154526": true, InstallVersion: true}, []string{"20261102172620", "20261104154526"}},
		"another, later recorded": {map[string]bool{"20261102172620": true, "20261106173341": true}, []string{"20261102172620"}},
	} {
		err := checkHistory("testset", files, tc.applied)
		var he *HistoryError
		if tc.unknown == nil {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if !errors.As(err, &he) || !slices.Equal(he.Unknown, tc.unknown) || he.Baseline != "20261105193024_baseline" {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "testset: the database's migrations are of another history: it has "+tc.unknown[0]) || !strings.Contains(msg, "20261105193024_baseline") {
			t.Errorf("%s: %q", name, msg)
		}
	}
}
