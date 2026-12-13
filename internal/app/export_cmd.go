package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

const exportUsage = `usage:
  app export <source> [flags] [<file>]
      the site's content written in the format "app import <source>"
      reads, into the file (one that is there is replaced); without it, or
      with "-", to the output. It changes nothing on the site.
      "app export <source> -h" - the source's flags.`

// runExport is "app export <source> …" (importkit.Source.Export: the
// modules register them).
func runExport(args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		printExportUsage(os.Stderr)
		return 2
	}
	src, ok := importkit.Lookup(args[0])
	if !ok || src.Export == nil {
		fmt.Fprintf(os.Stderr, "app export: nothing exports %q\n\n", args[0])
		printExportUsage(os.Stderr)
		return 2
	}
	r, code := parseExport(src, args[1:], os.Stderr)
	if r == nil {
		return code
	}
	if err := r.start(); err != nil {
		fmt.Fprintln(os.Stderr, "export:", err)
		return 1
	}
	return 0
}

// printExportUsage writes the usage of "app export" and what exports.
func printExportUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, exportUsage)
	_, _ = fmt.Fprintln(w, "\nsources:")
	none := true
	for _, s := range importkit.Sources() {
		if s.Export == nil {
			continue
		}
		none = false
		_, _ = fmt.Fprintf(w, "  app export %s [flags] [<file>]\n", s.Name)
		writeSummary(w, s.Export.Summary)
		_, _ = fmt.Fprintf(w, "      (module %s)\n", s.Module)
	}
	if none {
		_, _ = fmt.Fprintln(w, "  none: a module brings one")
	}
}

// exportRun - an export a command line asked for: its source, the run its
// flags configured, the file ("" - the output); boot - the site's language,
// time zone and address (nil - as they are).
type exportRun struct {
	src  importkit.Source
	run  importkit.ExportRunner
	file string
	boot func(context.Context) error
}

// parseExport reads the flags of an export of src; nil and the exit code -
// the usage was asked for or the flags are wrong (told to errOut).
func parseExport(src importkit.Source, args []string, errOut io.Writer) (*exportRun, int) {
	fs := flag.NewFlagSet("app export "+src.Name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	r := &exportRun{src: src, run: src.Export.New(fs)}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(errOut, "usage:\n  app export %s [flags] [<file>]\n", src.Name)
		writeSummary(errOut, src.Export.Summary)
		_, _ = fmt.Fprintln(errOut, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0
		}
		return nil, 2
	}
	if fs.NArg() > 1 {
		_, _ = fmt.Fprintln(errOut, "app export: one file (the flags go before it)")
		return nil, 2
	}
	if r.file = fs.Arg(0); r.file == "-" {
		r.file = ""
	}
	return r, 0
}

// start runs the export on the site of the config.
func (r *exportRun) start() error {
	cfg := loadConfig()
	if err := setupFiles(cfg.Files); err != nil {
		return err
	}
	db, drv, err := NewEntConn(&cfg.DB)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	r.boot = func(ctx context.Context) error { return bootImport(ctx, db, cfg) }
	return r.exec(context.Background(), db, sqldialect.Dialect(cfg.DB.Dialect()), generated.NewClient(generated.Driver(drv)), os.Stdout, os.Stderr)
}

// exec runs the export on the site's database db (its client): into the
// file, else to out; what there is to tell - to told.
func (r *exportRun) exec(ctx context.Context, db *sql.DB, d sqldialect.Dialect, client *generated.Client, out, told io.Writer) error {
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
	exp, err := importer.NewExport(ctx, importer.Config{Client: client, Source: r.src.Name, Out: told})
	if err != nil {
		return err
	}
	if r.file == "" {
		return r.run(ctx, exp, out)
	}
	if err := writeWhole(r.file, func(w io.Writer) error { return r.run(ctx, exp, w) }); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(told, "Written to %s\n", r.file)
	if entity.NewSystemSettings().Domain == "" {
		_, _ = fmt.Fprintln(told, "The site's address isn't set (Configuration → Site information): the files in it are from the site's root, another site can't download them.")
	}
	return nil
}

// writeWhole writes the file name with write: all of it, or - after an
// error - nothing, what was there stays.
func writeWhole(name string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".export-*")
	if err != nil {
		return err
	}
	err = errors.Join(write(f), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
