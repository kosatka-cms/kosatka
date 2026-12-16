// Package migrationsgen writes the next schema migration of every set
// whose ent tables changed, for MySQL and PostgreSQL (scripts/
// migrations_gen.sh starts the databases it needs). With -check it writes
// nothing and fails if a migration is missing - the files are behind the
// ent schemas - or if a site of the latest release would start the newer
// binary without a table or column it reads (checkRestart). The engine's
// cmd/migrations-gen runs it; so does a module
// from its own repository (kosatka.GenerateMigrations), for its own
// schema, from its tree.
//
//	go run ./cmd/migrations-gen -name add_feed_language
//	go run ./cmd/migrations-gen -check
package migrationsgen

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	// The PostgreSQL driver (sql.Open("pgx", …)).
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/modules/manifests"
)

// Main runs the generator on the command line's flags (-name, -check):
// the sets are the binary's - the engine's and the modules it imports.
func Main() {
	// The modules' tables make their own sets (migrations.Sets).
	manifests.Register()
	name := flag.String("name", "", "migration name (snake_case), e.g. add_feed_language")
	check := flag.Bool("check", false, "fail if the files are behind the ent schemas; write nothing")
	flag.Parse()
	if !*check && !regexp.MustCompile(`^[a-z0-9_]+$`).MatchString(*name) {
		fail("-name is required: lowercase letters, digits, underscores")
	}
	ctx := context.Background()
	// The project's root: each set's files are under it (the core's and
	// the modules' in this package, a module's own schema's in the
	// module - migrations.SourceDir); -check works on a copy of them.
	dir := "."
	if *check {
		tmp, err := os.MkdirTemp("", "migrations-check")
		if err != nil {
			fail(err.Error())
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		for _, src := range migrations.SourceDirs(".") {
			// The set's place in the tree (migrations.InTree), its files
			// or not yet.
			if parent := filepath.Dir(filepath.Dir(src)); dirExists(parent) {
				if err := os.MkdirAll(filepath.Join(tmp, parent), 0o755); err != nil {
					fail(err.Error())
				}
			}
			if !dirExists(src) {
				continue
			}
			if err := copyTree(src, filepath.Join(tmp, src)); err != nil {
				fail(err.Error())
			}
		}
		dir, *name = tmp, "check"
	}
	behind := false
	// The latest release, for the restart check (-check only; none - not
	// checked).
	tag := ""
	if *check {
		tag = latestTag()
	}
	var late []string
	for _, target := range []struct {
		d   sqldialect.Dialect
		env string
	}{{sqldialect.MySQL, "KOSATKA_TEST_MYSQL_DSN"}, {sqldialect.Postgres, "KOSATKA_TEST_POSTGRES_DSN"}} {
		dsn := os.Getenv(target.env)
		if dsn == "" {
			fail(target.env + " is not set: the test database server's address (the engine's scripts/migrations_gen.sh sets it)")
		}
		db, drop := freshDatabase(target.d, dsn)
		changed, err := migrations.Generate(ctx, db, target.d, dir, *name)
		drop()
		if err != nil {
			fail(fmt.Sprintf("%s: %v", target.d, err))
		}
		for _, s := range changed {
			if *check {
				behind = true
				fmt.Printf("%s/%s: the ent schema has changes without a migration:\n%s\n", target.d, s, newest(migrations.SourceDir(dir, target.d, s)))
			} else {
				fmt.Printf("%s/%s: new migration %q\n", target.d, s, *name)
			}
		}
		if tag != "" {
			late = append(late, checkRestart(ctx, target.d, dsn, tag)...)
		}
	}
	if behind {
		fail("write the migration with -name <name> (the engine's scripts/migrations_gen.sh <name>) and commit the files")
	}
	if len(late) > 0 {
		fmt.Printf("Since %s, what the newer binary reads but a site gets only after its restart:\n  %s\n", tag, strings.Join(late, "\n  "))
		fail("a migration that adds goes before the set's first unreleased one that drops or changes something " +
			"(migrate -apply -additive stops there until the restart): give it an earlier version, then the files' atlas.sum anew")
	}
}

// latestTag - the newest release tag HEAD has (git describe); "" - no
// git or no tag, with a note: the restart isn't checked.
func latestTag() string {
	out, err := exec.Command("git", "describe", "--tags", "--abbrev=0").Output()
	tag := strings.TrimSpace(string(out))
	if err != nil || tag == "" {
		fmt.Println("the restart isn't checked: no release tag (git describe --tags)")
		return ""
	}
	return tag
}

// checkRestart - what a site of release tag updated to these files lacks
// from its restart until "migrate -apply" has run the rest: a database
// with each set's files before the restart (migrations.BeforeRestart -
// the tag's files, then the newer ones up to the first that drops or
// changes something) against one with all of them, by table and column.
// The newer binary reads every table and column of the final schema as
// soon as it starts. A set with no files at the tag is new: a site
// installs it whole.
func checkRestart(ctx context.Context, d sqldialect.Dialect, dsn, tag string) []string {
	before, dropBefore := freshDatabase(d, dsn)
	defer dropBefore()
	all, dropAll := freshDatabase(d, dsn)
	defer dropAll()
	for _, db := range []*sql.DB{before, all} {
		must(migrations.Runner{DB: db, Dialect: d}.EnsureTable(ctx))
	}
	for _, s := range migrations.Sets() {
		files, err := migrations.Files(d, s.Name)
		must(err)
		first := files
		if released := releasedVersions(tag, migrations.SourceDir(".", d, s.Name)); len(released) > 0 {
			first = migrations.BeforeRestart(files, released)
		}
		apply(ctx, before, d, s.Name, first)
		apply(ctx, all, d, s.Name, files)
	}
	have := columns(ctx, before, d)
	missing := map[string][]string{}
	for table, cols := range columns(ctx, all, d) {
		for col := range cols {
			if !have[table][col] {
				missing[table] = append(missing[table], col)
			}
		}
	}
	var out []string
	for table, cols := range missing {
		if have[table] == nil {
			out = append(out, fmt.Sprintf("%s: table %s", d, table))
			continue
		}
		sort.Strings(cols)
		for _, col := range cols {
			out = append(out, fmt.Sprintf("%s: column %s.%s", d, table, col))
		}
	}
	sort.Strings(out)
	return out
}

// releasedVersions - the versions of the migration files in dir (from the
// project's root) at tag.
func releasedVersions(tag, dir string) map[string]bool {
	out, err := exec.Command("git", "ls-tree", "--name-only", tag, "--", filepath.ToSlash(dir)+"/").Output()
	if err != nil {
		fail(fmt.Sprintf("git ls-tree %s %s: %v", tag, dir, err))
	}
	versions := map[string]bool{}
	for _, p := range strings.Fields(string(out)) {
		if name := filepath.Base(p); strings.HasSuffix(name, ".sql") {
			versions[strings.SplitN(name, "_", 2)[0]] = true
		}
	}
	return versions
}

// apply runs the set's files on db, as the runner does.
func apply(ctx context.Context, db *sql.DB, d sqldialect.Dialect, set string, files []migrations.File) {
	r := migrations.Runner{DB: db, Dialect: d}
	for _, f := range files {
		must(r.Apply(ctx, set, f))
	}
}

// columns - db's tables and their columns.
func columns(ctx context.Context, db *sql.DB, d sqldialect.Dialect) map[string]map[string]bool {
	q := `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = DATABASE()`
	if d == sqldialect.Postgres {
		q = `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = current_schema()`
	}
	rows, err := db.QueryContext(ctx, q)
	must(err)
	defer func() { _ = rows.Close() }()
	out := map[string]map[string]bool{}
	for rows.Next() {
		var table, col string
		must(rows.Scan(&table, &col))
		if out[table] == nil {
			out[table] = map[string]bool{}
		}
		out[table][col] = true
	}
	must(rows.Err())
	return out
}

// freshDatabase creates an empty database on the server and returns it
// with a function dropping it.
func freshDatabase(d sqldialect.Dialect, dsn string) (*sql.DB, func()) {
	name := fmt.Sprintf("kosatka_gen_%d", time.Now().UnixNano())
	if d == sqldialect.MySQL {
		cfg, err := mysql.ParseDSN(dsn)
		if err != nil {
			fail(err.Error())
		}
		admin, err := sql.Open("mysql", cfg.FormatDSN())
		must(err)
		_, err = admin.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
		must(err)
		cfg.DBName = name
		cfg.ParseTime = true
		db, err := sql.Open("mysql", cfg.FormatDSN())
		must(err)
		return db, func() { _ = db.Close(); _, _ = admin.Exec("DROP DATABASE " + name); _ = admin.Close() }
	}
	admin, err := sql.Open("pgx", dsn)
	must(err)
	_, err = admin.Exec("CREATE DATABASE " + name)
	must(err)
	i := strings.LastIndex(dsn, "/")
	rest := ""
	if q := strings.Index(dsn[i:], "?"); q >= 0 {
		rest = dsn[i+q:]
	}
	db, err := sql.Open("pgx", dsn[:i+1]+name+rest)
	must(err)
	return db, func() {
		_ = db.Close()
		_, _ = admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		_ = admin.Close()
	}
}

// newest - the content of the directory's last migration file.
func newest(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err.Error()
	}
	last := ""
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name() > last {
			last = e.Name()
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, last))
	return string(b)
}

// dirExists - whether p is a directory.
func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func must(err error) {
	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "migrations-gen:", msg)
	os.Exit(1)
}
