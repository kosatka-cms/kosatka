package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

const settingsUsage = `usage:
  app settings export [-only <sections>] [-terms <vocabularies>|all] <file>
      writes the site's settings to the file ("-" - to the output):
        -only      the sections to write, comma-separated; default: all
        -terms     the vocabularies whose terms to write too ("all" - every
                   one's); default: the vocabularies without their terms
  app settings import [-apply] [-only <sections>] [-user <name>] <file>
      compares the file with the site and tells what would change:
        -apply     make the changes: all of them or, on an error, none;
                   nothing is deleted. The settings as they were are first
                   saved beside the file
        -only      the sections of the file to take; default: all it has
                   but roles - who may do what is taken only when named
        -user      the account new things are created as; default: the first
                   administrator
  The exit code is 1 when something of the file can't be applied.

sections: `

// runSettings is "app settings <command> …".
func runSettings(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "export":
			return runSettingsCommand(parseSettingsExport(args[1:], os.Stderr))
		case "import":
			return runSettingsCommand(parseSettingsImport(args[1:], os.Stderr))
		}
	}
	printSettingsUsage(os.Stderr)
	return 2
}

func printSettingsUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, settingsUsage+strings.Join(transfer.Sections(), ", "))
}

// settingsCommand - a parsed "app settings export" or "import", run on the
// site; its exit code.
type settingsCommand func(ctx context.Context, s *settingsSite, out io.Writer) (int, error)

// settingsSite - the site a command works on.
type settingsSite struct {
	*transfer.Site
	client *generated.Client
	// pictures - the pictures made in the image styles.
	pictures imagestyle.Repositories
}

// parseSettings reads a command's flags (set up by fs) and its file; "" -
// they are wrong, told to errOut.
func parseSettings(fs *flag.FlagSet, args []string, errOut io.Writer) string {
	fs.SetOutput(errOut)
	fs.Usage = func() { printSettingsUsage(errOut) }
	if fs.Parse(args) != nil {
		return ""
	}
	if fs.NArg() != 1 || fs.Arg(0) == "" {
		printSettingsUsage(errOut)
		return ""
	}
	return fs.Arg(0)
}

// commaList - a flag's comma-separated names.
func commaList(s string) []string {
	var out []string
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// parseSettingsExport - "app settings export …"; nil - the flags are wrong.
func parseSettingsExport(args []string, errOut io.Writer) settingsCommand {
	fs := flag.NewFlagSet("app settings export", flag.ContinueOnError)
	only := fs.String("only", "", "")
	terms := fs.String("terms", "", "")
	file := parseSettings(fs, args, errOut)
	if file == "" {
		return nil
	}
	opts := transfer.ReadOptions{Sections: commaList(*only), Terms: commaList(*terms)}
	if *terms == "all" {
		opts.Terms, opts.AllTerms = nil, true
	}
	return func(ctx context.Context, s *settingsSite, out io.Writer) (int, error) {
		f, err := s.Read(ctx, opts)
		if err != nil {
			return 1, err
		}
		if file == "-" {
			return 0, f.Write(out)
		}
		if err := writeSettings(f, file); err != nil {
			return 1, err
		}
		_, _ = fmt.Fprintf(out, "settings: %s (%s)\n", file, strings.Join(f.Sections, ", "))
		printLeftOut(out, f.LeftOut)
		return 0, nil
	}
}

// writeSettings writes f to a new file; one that is there is not written
// over.
func writeSettings(f *transfer.File, file string) error {
	w, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Write(w), w.Close()); err != nil {
		_ = os.Remove(file)
		return err
	}
	return nil
}

// parseSettingsImport - "app settings import …"; nil - the flags are wrong.
func parseSettingsImport(args []string, errOut io.Writer) settingsCommand {
	fs := flag.NewFlagSet("app settings import", flag.ContinueOnError)
	apply := fs.Bool("apply", false, "")
	only := fs.String("only", "", "")
	user := fs.String("user", "", "")
	file := parseSettings(fs, args, errOut)
	if file == "" {
		return nil
	}
	return func(ctx context.Context, s *settingsSite, out io.Writer) (int, error) {
		data, err := os.ReadFile(file)
		if err != nil {
			return 1, err
		}
		f, err := transfer.Parse(data)
		if err != nil {
			return 1, fmt.Errorf("%s: %w", file, err)
		}
		opts := transfer.Options{Sections: commaList(*only)}
		if opts.User, err = importer.Account(ctx, s.client, *user, 0); err != nil {
			return 1, err
		}
		plan, err := s.Compare(ctx, f, opts)
		if err != nil {
			return 1, err
		}
		printPlan(out, plan)
		code := 0
		if plan.Refused() > 0 {
			code = 1
		}
		switch {
		case plan.Applicable() == 0:
			_, _ = fmt.Fprintln(out, "Nothing to apply.")
			return code, nil
		case !*apply:
			_, _ = fmt.Fprintln(out, "Nothing is changed yet: app settings import -apply makes the changes.")
			return code, nil
		}
		return code, s.apply(ctx, f, opts, file, out)
	}
}

// apply applies f, read from file, the settings as they are saved beside it
// first.
func (s *settingsSite) apply(ctx context.Context, f *transfer.File, opts transfer.Options, file string, out io.Writer) error {
	before, err := s.Read(ctx, transfer.ReadOptions{AllTerms: true})
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(file, filepath.Ext(file)) + ".before-" + time.Now().Format("20060102-150405")
	saved := name + ".yaml"
	err = writeSettings(before, saved)
	// Applied twice within a second: the rest, then the roles.
	for n := 2; errors.Is(err, fs.ErrExist); n++ {
		saved = fmt.Sprintf("%s-%d.yaml", name, n)
		err = writeSettings(before, saved)
	}
	if err != nil {
		return fmt.Errorf("saving the settings as they are, nothing is changed: %w", err)
	}
	_, _ = fmt.Fprintf(out, "The settings as they were: %s\n", saved)
	plan, err := s.Apply(ctx, f, opts)
	if err != nil {
		return fmt.Errorf("nothing is changed: %w", err)
	}
	_, _ = fmt.Fprintf(out, "Applied: %d. Restart the site: it reads some of the settings at start.\n", plan.Applicable())
	for _, style := range plan.ImageStyles() {
		if err := s.pictures.ClearStyleCache(ctx, style); err != nil {
			return fmt.Errorf("the settings are applied; the pictures made in the image style %s before are not cleared (clear them on the Performance page): %w", style, err)
		}
	}
	return nil
}

// printPlan tells a comparison: what is added, changed and refused, what
// only the site has.
func printPlan(out io.Writer, p *transfer.Plan) {
	marks := map[transfer.Status]string{transfer.Added: "+", transfer.Changed: "~", transfer.OnlyHere: "="}
	section := ""
	for _, c := range p.Changes {
		if c.Section() != section {
			section = c.Section()
			_, _ = fmt.Fprintf(out, "%s\n", section)
		}
		mark := marks[c.Status]
		if len(c.Problems) > 0 {
			mark = "!"
		}
		_, _ = fmt.Fprintf(out, "  %s %s %s", mark, c.Kind, c.Name)
		if c.Label != "" {
			_, _ = fmt.Fprintf(out, " (%s)", c.Label)
		}
		_, _ = fmt.Fprintln(out)
		for _, d := range c.Differences {
			_, _ = fmt.Fprintf(out, "      %s: %s -> %s\n", d.Key, orNone(d.Here), orNone(d.File))
		}
		for _, t := range c.Problems {
			_, _ = fmt.Fprintf(out, "      can't be applied: %s\n", t)
		}
		for _, t := range c.Warnings {
			_, _ = fmt.Fprintf(out, "      note: %s\n", t)
		}
	}
	if len(p.MissingModules) > 0 {
		_, _ = fmt.Fprintf(out, "Modules on there and not here: %s\n", strings.Join(p.MissingModules, ", "))
	}
	if len(p.MissingThemes) > 0 {
		_, _ = fmt.Fprintf(out, "Themes not here, their blocks' places are passed over: %s\n", strings.Join(p.MissingThemes, ", "))
	}
	if len(p.MissingPermissions) > 0 {
		_, _ = fmt.Fprintf(out, "Permissions not here, of a module that isn't on or a content type that isn't here, are passed over: %s\n", strings.Join(p.MissingPermissions, "; "))
	}
	printLeftOut(out, p.LeftOut)
	if p.RolesLeft {
		_, _ = fmt.Fprintf(out, "The file has roles and their permissions: they are compared and applied only with -only %s\n", transfer.SectionRoles)
	}
	added := p.Count(func(c transfer.Change) bool { return c.Applied() && c.Status == transfer.Added })
	only := p.Count(func(c transfer.Change) bool { return c.Status == transfer.OnlyHere })
	_, _ = fmt.Fprintf(out, "+ to add: %d, ~ to change: %d, ! can't be applied: %d, = only on this site, stays: %d\n",
		added, p.Applicable()-added, p.Refused(), only)
}

// printLeftOut tells what of the settings the file doesn't have.
func printLeftOut(out io.Writer, left []transfer.LeftOut) {
	for _, l := range left {
		_, _ = fmt.Fprintf(out, "Not in the file: %s - %s\n", l.Name, l.Setting)
	}
}

// orNone - a value of a comparison, a word for none.
func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// runSettingsCommand runs cmd on the site of the config; nil - its flags
// were wrong.
func runSettingsCommand(cmd settingsCommand) int {
	if cmd == nil {
		return 2
	}
	cfg := loadConfig()
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "settings:", err)
		return 1
	}
	if err := setupFiles(cfg.Files); err != nil {
		return fail(err)
	}
	db, drv, err := NewEntConn(&cfg.DB)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	s, err := newSettingsSite(ctx, db, sqldialect.Dialect(cfg.DB.Dialect()), generated.NewClient(generated.Driver(drv)))
	if err != nil {
		return fail(err)
	}
	code, err := cmd(ctx, s, os.Stdout)
	if err != nil {
		return fail(err)
	}
	return code
}

// newSettingsSite - the site on db: its modules loaded, no migrations
// pending.
func newSettingsSite(ctx context.Context, db *sql.DB, d sqldialect.Dialect, client *generated.Client) (*settingsSite, error) {
	if err := service.LoadModules(ctx, database.NewModuleRepository(db)); err != nil {
		return nil, err
	}
	runner := migrations.Runner{DB: db, Dialect: d}
	steps, err := runner.Plan(ctx, migrations.CoreSet)
	if err != nil {
		return nil, err
	}
	if len(steps) > 0 {
		return nil, errors.New("the database has pending migrations: run app migrate -apply first")
	}
	return &settingsSite{
		Site:     transfer.New(db, client, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))),
		client:   client,
		pictures: imagestyle.Repositories{imagestyle.NewStorageRepository(paths.PublicStore()), imagestyle.NewStorageRepository(paths.PrivateStore())},
	}, nil
}
