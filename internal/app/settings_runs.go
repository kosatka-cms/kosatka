package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/transfer"
)

// settingsDir - where the file of settings uploaded in the admin and the
// settings as they were before it are, in the private files directory.
const settingsDir = "settings-transfer"

// newSettingsRuns - the settings transfer in the admin: on the site's
// database, the site taking what it changed at once (the command needs a
// restart).
func newSettingsRuns(s *wiring) *settingsrun.Runs {
	logger := s.baseLogger.With("component", "settings-transfer")
	return settingsrun.New(s.ctx, settingsrun.Config{
		Dir:     filepath.Join(paths.PrivateFilesDir(), settingsDir),
		Logger:  logger,
		Site:    func() *transfer.Site { return transfer.New(s.drv.DB(), s.client, logger) },
		Refresh: s.takeSettings,
	})
}

// takeSettings - the running site takes the settings another instance of
// its services wrote to the database: what is kept in memory is dropped or
// read again, the pictures made in the changed image styles are cleared.
func (s *wiring) takeSettings(ctx context.Context, styles []string) error {
	s.seoService.Reset()
	s.breadcrumbService.Reset()
	s.searchService.Reset()
	s.permissionService.Reset()
	s.dateFormatService.Reset()
	s.siteInformationRepo.Forget()
	s.contentAccess.Invalidate()
	errs := []error{service.LoadImageStyleFormats(ctx, s.imageStyleAdminService)}
	formats, err := s.textFormatService.TextFormats(ctx)
	if err == nil {
		service.LoadTextFormatFilters(formats)
	}
	errs = append(errs, err)
	for _, style := range styles {
		if err := s.images.caches.ClearStyleCache(ctx, style); err != nil {
			errs = append(errs, fmt.Errorf("the pictures in the image style %s: %w", style, err))
		}
	}
	// The last: it renders with all of these.
	s.cacheService.ForceUpdate()
	return errors.Join(errs...)
}
