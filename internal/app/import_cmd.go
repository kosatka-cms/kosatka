package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

const importUsage = `usage:
  app import <source> [flags] <arguments>
      content from elsewhere, brought by a module's source: what an
      import brought is recorded, and a run again brings only what is
      new. The flags every source has:
        -dry-run   read and tell what would be imported; change nothing
        -user      the account the import is done as (its name); what has
                   no author of its own is its (default: the first
                   administrator)
      "app import <source> -h" - the source's own flags.`

// downloadTimeout - one file a source downloads (Import.Fetch).
const downloadTimeout = 2 * time.Minute

// errPendingMigrations - the database is behind the binary: an import
// writes what the migrations add.
var errPendingMigrations = errors.New("the database has pending migrations: run app migrate -apply first")

// runImport is "app import <source> …" (importkit.Sources: the modules
// register them).
func runImport(args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		printImportUsage(os.Stderr)
		return 2
	}
	src, ok := importkit.Lookup(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "app import: no source %q\n\n", args[0])
		printImportUsage(os.Stderr)
		return 2
	}
	return runImportSource(src, args[1:], os.Stdout)
}

// printImportUsage writes the usage of "app import" and its sources.
func printImportUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, importUsage)
	_, _ = fmt.Fprintln(w, "\nsources:")
	list := importkit.Sources()
	if len(list) == 0 {
		_, _ = fmt.Fprintln(w, "  none: a module brings one")
	}
	for _, s := range list {
		_, _ = fmt.Fprintf(w, "  app import %s [flags] %s\n", s.Name, s.Args)
		writeSummary(w, s.Summary)
		_, _ = fmt.Fprintf(w, "      (module %s)\n", s.Module)
	}
}

// writeSummary writes a source's summary, indented.
func writeSummary(w io.Writer, summary string) {
	for _, line := range strings.Split(strings.TrimSpace(summary), "\n") {
		_, _ = fmt.Fprintf(w, "      %s\n", strings.TrimSpace(line))
	}
}

// runImportSource runs an import of src: its flags and arguments args,
// its progress and report to out.
func runImportSource(src importkit.Source, args []string, out io.Writer) int {
	r, code := parseImport(src, args, os.Stderr)
	if r == nil {
		return code
	}
	cfg := loadConfig()
	if err := setupFiles(cfg.Files); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	outbound.SetAllowPrivate(cfg.Outbound.AllowPrivateNetworks)
	db, drv, err := NewEntConn(&cfg.DB)
	if err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	defer func() { _ = db.Close() }()
	client := generated.NewClient(generated.Driver(drv))
	if err := r.exec(context.Background(), db, sqldialect.Dialect(cfg.DB.Dialect()), client, outbound.Client(downloadTimeout), out); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	return 0
}

// importRun - an import a command line asked for: its source, the run
// its flags configured, the common flags, the arguments.
type importRun struct {
	src    importkit.Source
	run    importkit.Runner
	dryRun bool
	user   string
	args   []string
}

// parseImport reads the flags of an import of src (the common ones and
// the source's); nil and the exit code - the usage was asked for or the
// flags are wrong (told to errOut).
func parseImport(src importkit.Source, args []string, errOut io.Writer) (*importRun, int) {
	fs := flag.NewFlagSet("app import "+src.Name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	r := &importRun{src: src}
	fs.BoolVar(&r.dryRun, "dry-run", false, "read and tell what would be imported; change nothing")
	fs.StringVar(&r.user, "user", "", "the account the import is done as (its name); default: the first administrator")
	r.run = src.New(fs)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(errOut, "usage:\n  app import %s [flags] %s\n", src.Name, src.Args)
		writeSummary(errOut, src.Summary)
		_, _ = fmt.Fprintln(errOut, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0
		}
		return nil, 2
	}
	r.args = fs.Args()
	return r, 0
}

// exec runs the import on the site's database db (its client): the
// source's module on, no migrations pending; the progress, the source's
// report and the redirects' to out.
func (r *importRun) exec(ctx context.Context, db *sql.DB, d sqldialect.Dialect, client *generated.Client, httpc *http.Client, out io.Writer) error {
	if err := service.LoadModules(ctx, database.NewModuleRepository(db)); err != nil {
		return err
	}
	if !service.ModuleEnabled(r.src.Module) {
		return fmt.Errorf("the module %s of the source %s is off: enable it on the Modules page", r.src.Module, r.src.Name)
	}
	// The import writes what the core's migrations add (and the source's
	// module's): none may be pending.
	runner := migrations.Runner{DB: db, Dialect: d}
	for _, set := range migrations.Sets() {
		if set.Name != migrations.CoreSet && set.Name != r.src.Module {
			continue
		}
		steps, err := runner.Plan(ctx, set.Name)
		if err != nil {
			return err
		}
		if len(steps) > 0 {
			return errPendingMigrations
		}
	}
	imp, err := importer.New(ctx, importer.Config{
		Client: client, Source: r.src.Name, DryRun: r.dryRun, User: r.user, Out: out, HTTP: httpc,
	})
	if err != nil {
		return err
	}
	err = r.run(ctx, imp, r.args)
	if err == nil {
		err = imp.Finish(ctx)
	}
	writeImportRedirects(out, imp)
	return err
}

// writeImportRedirects tells what the import did with the redirects:
// added (the site reads them at start), none from the addresses the site
// answers.
func writeImportRedirects(out io.Writer, imp *importer.Import) {
	added, skipped := imp.Redirects()
	if added > 0 {
		_, _ = fmt.Fprintf(out, "  redirects from the old addresses: %d\n", added)
	}
	if len(skipped) > 0 {
		_, _ = fmt.Fprintf(out, "  old addresses the site answers itself, no redirect: %s\n", strings.Join(skipped, ", "))
	}
	if added > 0 {
		_, _ = fmt.Fprintln(out, "Restart the site: it reads the redirects at start.")
	}
}
