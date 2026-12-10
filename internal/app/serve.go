package app

import (
	"context"
	coreSQL "database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"

	"entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/interfaces/middleware"
	"github.com/kosatka-cms/kosatka/internal/lib/dbwatch"
	"github.com/kosatka-cms/kosatka/internal/paths"
)

// serveConfig - the server's config and, when there is no config file
// yet, where the web installer writes one: the file's (-config,
// CONFIG_PATH or config.yaml in the working directory) when it is there,
// else the environment's (config.LoadEnv). Without either the process
// exits with the reason.
func serveConfig() (cfg *config.Config, writeTo string) {
	path, given := config.Path()
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return loadConfig(), ""
	case !errors.Is(err, os.ErrNotExist):
		fmt.Fprintln(os.Stderr, "app: the config:", err)
		os.Exit(1)
	case given:
		fmt.Fprintf(os.Stderr, "app: no config at %s: the environment's settings serve; the installer writes the file there\n", path)
	}
	cfg, err = config.LoadEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "app:", err)
		os.Exit(1)
	}
	if cfg.EngineDir != "" {
		paths.SetEngineDir(cfg.EngineDir)
	}
	return cfg, path
}

// siteServer - the process's handler: the web installer's until the site
// is installed, then the site's (start); what the site runs, stopped by
// stop.
type siteServer struct {
	ctx context.Context
	log *slog.Logger

	handler atomic.Pointer[http.Handler]

	mu      sync.Mutex
	db      *coreSQL.DB
	jobs    backgroundJobs
	metrics *http.Server
}

func (s *siteServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(*s.handler.Load()).ServeHTTP(w, r)
}

// serve - h answers the requests from now on.
func (s *siteServer) serve(h http.Handler) { s.handler.Store(&h) }

// start builds the site on db and returns its handler: the secrets in
// the database sealed with the site's key, the database watched, the
// metrics served (cfg.Metrics.Listen), the background jobs running until
// the process's context ends.
func (s *siteServer) start(cfg *config.Config, db *coreSQL.DB, drv *sql.Driver) http.Handler {
	setupSecrets(s.ctx, cfg, db, s.log)
	// Whether the database answers, pinged every few seconds: while it
	// doesn't, the site answers 503 at once and the background work waits.
	watch := dbwatch.New(db.PingContext, s.log.With("component", "dbwatch"))
	watch.Start(s.ctx)
	reg := newMetricsRegistry(cfg, db, watch)
	observer := middleware.NewHTTPObserver(reg, requestLogger(cfg, s.log))
	handler, jobs := buildHandler(s.ctx, http.NewServeMux(), drv, cfg, s.log, observer, watch)
	metrics := startMetricsServer(cfg.Metrics.Listen, reg, s.log)
	s.mu.Lock()
	s.db, s.jobs, s.metrics = db, jobs, metrics
	s.mu.Unlock()
	return handler
}

// useDB - the database the server closes when it stops (the installer's
// before the site starts on it).
func (s *siteServer) useDB(db *coreSQL.DB) {
	s.mu.Lock()
	s.db = db
	s.mu.Unlock()
}

// stop ends what start began, after the HTTP server's shutdown and the
// process's context: the metrics server, the background jobs (waited
// for until ctx ends), the database; false - something didn't end well.
func (s *siteServer) stop(ctx context.Context) bool {
	s.mu.Lock()
	db, jobs, metrics := s.db, s.jobs, s.metrics
	s.mu.Unlock()
	ok := true
	if metrics != nil {
		if err := metrics.Shutdown(ctx); err != nil {
			s.log.Warn("the metrics server forced to shutdown", "error", err)
		}
	}
	if !jobs.Wait(ctx) {
		s.log.Warn("the background jobs didn't end in time")
	}
	if db != nil {
		if err := db.Close(); err != nil {
			s.log.Error("error closing database connection", "error", err)
			ok = false
		} else {
			s.log.Info("Database connection closed")
		}
	}
	return ok
}
