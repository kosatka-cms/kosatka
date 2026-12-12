package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// DownloadTimeout - one file a source downloads (Import.Fetch): the
// timeout of Config.HTTP.
const DownloadTimeout = 2 * time.Minute

// finishTimeout - how long Finish may take after a run that was stopped:
// the site is stopping, perhaps.
const finishTimeout = 20 * time.Second

// Check - whether src may run on the database db: its module on (the
// states as loaded, service.LoadModules), none of the migrations of the
// core and of the module pending - an import writes what they add.
func Check(ctx context.Context, db *sql.DB, d sqldialect.Dialect, src importkit.Source) error {
	if !service.ModuleEnabled(src.Module) {
		label := src.Module
		if m, ok := entity.ModuleByName(src.Module); ok {
			label = i18n.T(ctx, m.Label)
		}
		return i18n.Errorf("The module @module is off: enable it on the Modules page.", "@module", label)
	}
	runner := migrations.Runner{DB: db, Dialect: d}
	for _, set := range migrations.Sets() {
		if set.Name != migrations.CoreSet && set.Name != src.Module {
			continue
		}
		steps, err := runner.Plan(ctx, set.Name)
		if err != nil {
			return err
		}
		if len(steps) > 0 {
			return i18n.Errorf("The database has pending migrations: run app migrate -apply first.")
		}
	}
	return nil
}

// Run runs the source's run through imp and ends it (Finish): after a
// failure too, or a stop (ctx cancelled) - what was brought stays.
func (imp *Import) Run(ctx context.Context, run importkit.Runner, args []string) error {
	err := run(ctx, imp, args)
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
		defer cancel()
	}
	return errors.Join(err, imp.Finish(ctx))
}

// WriteRedirects writes to w what the import did with the redirects:
// those added, the old addresses the site answers itself (none added).
func (imp *Import) WriteRedirects(ctx context.Context, w io.Writer) {
	if imp.redirects > 0 {
		_, _ = fmt.Fprintln(w, "  "+i18n.T(ctx, "redirects from the old addresses: @count", "@count", imp.redirects))
	}
	if len(imp.skipped) > 0 {
		_, _ = fmt.Fprintln(w, "  "+i18n.T(ctx, "old addresses the site answers itself, no redirect: @addresses", "@addresses", strings.Join(imp.skipped, ", ")))
	}
}

// Wrote - whether the import changed the site.
func (imp *Import) Wrote() bool { return imp.wrote }
