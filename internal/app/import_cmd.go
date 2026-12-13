package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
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
	r.boot = func(ctx context.Context) error { return bootImport(ctx, db, cfg) }
	if err := r.exec(context.Background(), db, sqldialect.Dialect(cfg.DB.Dialect()), client, outbound.Downloads(importer.DownloadTimeout), out); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	return 0
}

// bootImport sets the site's time zone, address and interface language, as
// the site boots: what a source reads is written by the site's people -
// "Да", a day without its zone; its files' addresses are the site's.
func bootImport(ctx context.Context, db *sql.DB, cfg *config.Config) error {
	if _, err := translationsService(ctx, db, cfg, cfg.TranslationsCatalogURL, os.Stderr); err != nil {
		return fmt.Errorf("the site's translations: %w", err)
	}
	info, err := database.NewSiteInformationRepository(db).Get(ctx)
	if err != nil {
		return fmt.Errorf("loading the site information: %w", err)
	}
	service.NewSiteURL(cfg.PublicBaseURL).Apply(info.BaseURL)
	if info.Timezone == "" {
		return nil
	}
	return sitetime.Set(info.Timezone)
}

// importRun - an import a command line asked for: its source, the run
// its flags configured, the common flags, the arguments; boot - the
// site's language and time zone (nil - as they are).
type importRun struct {
	src    importkit.Source
	run    importkit.Runner
	dryRun bool
	user   string
	args   []string
	boot   func(context.Context) error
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
// source's module on, no migrations pending (importer.Check); the
// progress, the source's report and the redirects' to out.
func (r *importRun) exec(ctx context.Context, db *sql.DB, d sqldialect.Dialect, client *generated.Client, httpc *http.Client, out io.Writer) error {
	if err := service.LoadModules(ctx, database.NewModuleRepository(db)); err != nil {
		return err
	}
	if err := importer.Check(ctx, db, d, r.src); err != nil {
		return err
	}
	if r.boot != nil {
		if err := r.boot(ctx); err != nil {
			return err
		}
	}
	// The commands speak English, whatever the site's language.
	ctx = i18n.WithLang(ctx, i18n.SourceLanguage)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	uploads := files.NewFileUploadService(paths.PublicStore(), database.NewUploadSettingsRepository(db), database.NewAccountSettingsRepository(db), database.NewTextFormatRepository(client), logger)
	uploads.SetPrivateStore(paths.PrivateStore())
	imp, err := importer.New(ctx, importer.Config{
		Client: client, Source: r.src.Name, DryRun: r.dryRun, User: r.user, Out: out, HTTP: httpc, Uploads: uploads, Logger: logger,
	})
	if err != nil {
		return err
	}
	err = imp.Run(ctx, r.run, r.args)
	imp.WriteRedirects(ctx, out)
	if added, _ := imp.Redirects(); added > 0 {
		_, _ = fmt.Fprintln(out, "Restart the site: it reads the redirects at start.")
	}
	return err
}
