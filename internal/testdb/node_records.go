//go:build dbintegration

package testdb

import (
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
)

// NodeRecords - for a test that inserts nodes with SQL of its own: every
// node without a field record (field_records) gets one of its number, as
// the engine's node creation gives it, and both counters - the records'
// (the engine's nodes take their numbers from it) and the nodes' (an
// INSERT without an id) - go past every number taken. Call it after the
// inserts, and before an insert without an id that follows nodes the
// engine made (PostgreSQL's sequences don't follow explicit ids).
func NodeRecords(t *testing.T, db DB) {
	t.Helper()
	if _, err := db.DB.Exec(`INSERT INTO field_records (id, node_id)
		SELECT n.id, n.id FROM nodes n WHERE NOT EXISTS (SELECT 1 FROM field_records r WHERE r.id = n.id)`); err != nil {
		t.Fatalf("the nodes' field records: %v", err)
	}
	if db.Dialect != sqldialect.Postgres {
		return // MySQL's AUTO_INCREMENT follows explicit ids
	}
	for _, table := range []string{"nodes", "field_records"} {
		if _, err := db.DB.Exec(`SELECT setval(pg_get_serial_sequence('` + table + `', 'id'), GREATEST(
			(SELECT COALESCE(MAX(id), 0) FROM nodes), (SELECT COALESCE(MAX(id), 0) FROM field_records), 1))`); err != nil {
			t.Fatalf("the counter of %s: %v", table, err)
		}
	}
}
