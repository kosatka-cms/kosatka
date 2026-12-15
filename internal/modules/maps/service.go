package maps

import (
	"context"
	"log/slog"
	"sync"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// Service - the module's settings (kept in memory once read) and what its
// maps show: a location field's points, what a View finds.
type Service struct {
	repo   *Repo
	views  modulekit.ViewReader
	types  modulekit.ContentTypeService
	logger *slog.Logger

	mu       sync.Mutex
	settings *Settings
}

// NewService creates a Service.
func NewService(repo *Repo, views modulekit.ViewReader, types modulekit.ContentTypeService, logger *slog.Logger) *Service {
	return &Service{repo: repo, views: views, types: types, logger: logger}
}

// Settings returns the module's settings (the defaults when they can't be
// read).
func (s *Service) Settings(ctx context.Context) Settings {
	s.mu.Lock()
	cached := s.settings
	s.mu.Unlock()
	if cached != nil {
		return *cached
	}
	st, err := s.repo.Settings(ctx)
	if err != nil {
		modulekit.LogFallback(s.logger, err, "map settings (the defaults used)")
		return defaultSettings()
	}
	s.mu.Lock()
	s.settings = &st
	s.mu.Unlock()
	return st
}

// SaveSettings saves the settings (normalized: Settings.normalize).
func (s *Service) SaveSettings(ctx context.Context, st Settings) error {
	st = st.normalize()
	if err := s.repo.SaveSettings(ctx, st); err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = &st
	s.mu.Unlock()
	return nil
}
