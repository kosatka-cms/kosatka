package app

import (
	"context"
	"io"
	"path/filepath"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// importsDir - where the files uploaded for an import and what came of it
// are, in the private files directory.
const importsDir = "import"

// newImportRuns - the imports run from the admin: on the site's database,
// the site taking what they changed at once (the command needs a restart).
func newImportRuns(s *wiring) *importrun.Runs {
	db, dialect := s.drv.DB(), sqldialect.Dialect(s.cfg.DB.Dialect())
	httpc := outbound.Downloads(importer.DownloadTimeout)
	return importrun.New(s.ctx, importrun.Config{
		Dir:    filepath.Join(paths.PrivateFilesDir(), importsDir),
		Logger: s.baseLogger.With("component", "import"),
		Check: func(ctx context.Context, src importkit.Source) error {
			return importer.Check(ctx, db, dialect, src)
		},
		Run: func(ctx context.Context, job importrun.Job) (bool, error) {
			imp, err := importer.New(ctx, importer.Config{
				Client: s.client, Source: job.Source.Name, DryRun: job.DryRun, UserID: job.UserID,
				Out: job.Out, OnProgress: job.OnProgress, OnRows: job.OnRows, OnRow: job.OnRow, HTTP: httpc, Uploads: s.fileUploadService,
				Logger: s.baseLogger.With("component", "import"),
			})
			if err != nil {
				return false, err
			}
			err = imp.Run(ctx, job.Run, job.Args)
			imp.WriteRedirects(ctx, job.Out)
			job.OnRedirects(imp.Redirects())
			return imp.Wrote(), err
		},
		Open: func(ctx context.Context, src importkit.Source, userID int) (importkit.Import, error) {
			return importer.New(ctx, importer.Config{Client: s.client, Source: src.Name, DryRun: true, UserID: userID})
		},
		OpenExport: func(ctx context.Context, src importkit.Source) (importkit.Export, error) {
			return importer.NewExport(ctx, importer.Config{Client: s.client, Source: src.Name, Out: io.Discard})
		},
		Refresh: func(ctx context.Context) error {
			// A content type's body may take a new text format, whose
			// filters the texts need.
			formats, err := s.textFormatService.TextFormats(ctx)
			if err != nil {
				return err
			}
			service.LoadTextFormatFilters(formats)
			if err := s.bg.redirect.RefreshCache(ctx); err != nil {
				return err
			}
			s.cacheService.ForceUpdate()
			return nil
		},
	})
}
