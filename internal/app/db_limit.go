package app

import (
	"context"
	coreSQL "database/sql"
	"log/slog"
	"strconv"
	"time"

	"github.com/kosatka-cms/kosatka/internal/config"
)

// Pool sizes when the config sets none.
const (
	defaultMaxOpenConns = 25
	defaultMaxIdleConns = 5
)

// maxOpenConns - the most connections the pool opens (db.max_open_conns,
// else defaultMaxOpenConns).
func maxOpenConns(cfg *config.DBConfig) int {
	if cfg.MaxOpenConns > 0 {
		return cfg.MaxOpenConns
	}
	return defaultMaxOpenConns
}

// warnPoolOverServerLimit warns when the pool may open as many
// connections as the database server takes in all: one the server
// refuses fails the request at once (MySQL's "Too many connections"),
// where one over the pool's own limit only waits for a free one - and
// the site is rarely the server's only client (another site, a dump,
// a migration).
func warnPoolOverServerLimit(ctx context.Context, db *coreSQL.DB, cfg *config.DBConfig, log *slog.Logger) {
	limit, err := serverMaxConnections(ctx, db, cfg.Dialect())
	if err != nil {
		log.Debug("couldn't read the database server's connection limit", "error", err)
		return
	}
	if open := maxOpenConns(cfg); limit > 0 && open >= limit {
		log.Warn("the database pool may open every connection the database server takes: set db.max_open_conns (DB_MAX_OPEN_CONNS) below it, leaving room for its other clients",
			"max_open_conns", open, "server_max_connections", limit)
	}
}

// serverMaxConnections - the database server's max_connections.
func serverMaxConnections(ctx context.Context, db *coreSQL.DB, dialect string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := "SELECT @@max_connections"
	if dialect == config.DriverPostgres {
		query = "SHOW max_connections"
	}
	var v string
	if err := db.QueryRowContext(ctx, query).Scan(&v); err != nil {
		return 0, err
	}
	return strconv.Atoi(v)
}
