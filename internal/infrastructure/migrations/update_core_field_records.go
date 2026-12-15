package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
)

// The fields' values move from the nodes to their records
// (field_records): a value row's owner is its record_id, not its
// node_id. The files around the two steps:
//
//   - field_records (adds): the table, and record_id beside node_id in
//     each value table;
//   - fillFieldRecords, before the restart: a record for each node, of
//     its number, a term's record (nodes.term_id) as a record of the
//     term; record_id filled from node_id; the records' counter past the
//     nodes' - the new binary's nodes take their numbers from it;
//   - field_records_node_keys (changes, after the restart): node_id loses
//     its foreign key to the nodes and may be empty - the new binary
//     writes record_id alone;
//   - moveTermRecords, after the restart: the same for what the older
//     binary wrote before the restart, and the terms' nodes deleted;
//   - field_records_done: node_id dropped, record_id required, the
//     nodes' term_id dropped; field_records_components: a component's
//     item_id is its record's.
func init() {
	RegisterUpdate(CoreSet, Update{Version: "20261215184600", Description: "field_records_fill", Run: fillFieldRecords})
	RegisterUpdate(CoreSet, Update{Version: "20261215184700", Description: "field_records_terms", Run: moveTermRecords})
}

// recordValueTables - the value tables whose rows move to the records,
// as they were when the steps were released.
var recordValueTables = []string{
	"field_value_bool", "field_value_component", "field_value_date", "field_value_file", "field_value_file_multi",
	"field_value_link", "field_value_list", "field_value_list_multi", "field_value_location", "field_value_number",
	"field_value_reference", "field_value_reference_multi", "field_value_taxonomy", "field_value_taxonomy_multi",
	"field_value_text", "field_value_user",
}

// recordsMargin - the numbers left between the nodes' counter and the
// records' before the restart: the older binary still adds nodes, of the
// nodes' counter, and the new one mustn't take their numbers.
const recordsMargin = 1000

// fillFieldRecords - before the restart: fillRecords, the records'
// counter recordsMargin past the nodes'.
func fillFieldRecords(ctx context.Context, env Env) error {
	return fillRecords(ctx, env, recordsMargin)
}

// moveTermRecords - after the restart: fillRecords again, for the nodes
// and the values the older binary wrote meanwhile, then the terms' nodes
// deleted: their records (of the same numbers) hold their values now.
func moveTermRecords(ctx context.Context, env Env) error {
	if err := fillRecords(ctx, env, 0); err != nil {
		return err
	}
	if _, err := env.DB.ExecContext(ctx, `DELETE FROM nodes WHERE term_id IS NOT NULL`); err != nil {
		return fmt.Errorf("deleting the terms' nodes: %w", err)
	}
	return nil
}

// fillRecords gives each node a record of its number (a node of content
// or a component: node_id; a term's: term_id and its vocabulary's field
// set), points the value rows at them (record_id = node_id) and sets the
// records' counter margin past the nodes' (recordsCounter): the numbers
// of new nodes come from it now. A value row whose node is gone (deleted
// once the value tables' foreign keys to the nodes were dropped) is
// deleted. Run again it adds only what is missing.
func fillRecords(ctx context.Context, env Env, margin int) error {
	steps := []struct{ what, query string }{
		// A record already of a node's number but of no owner: a number
		// the new binary took for a node it hadn't bound yet.
		{"binding the records of the nodes' numbers",
			`UPDATE field_records SET node_id = id
			WHERE node_id IS NULL AND component_parent_id IS NULL AND term_id IS NULL
			AND id IN (SELECT id FROM nodes WHERE term_id IS NULL)`},
		{"making the nodes' records",
			`INSERT INTO field_records (id, node_id)
			SELECT n.id, n.id FROM nodes n
			WHERE n.term_id IS NULL AND NOT EXISTS (SELECT 1 FROM field_records r WHERE r.id = n.id)`},
		{"making the terms' records",
			`INSERT INTO field_records (id, term_id, content_type_id)
			SELECT n.id, n.term_id, ct.id FROM nodes n
			JOIN taxonomy_term_data t ON t.id = n.term_id JOIN content_types ct ON ct.vocabulary_id = t.vid
			WHERE n.term_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM field_records r WHERE r.id = n.id)
			AND NOT EXISTS (SELECT 1 FROM field_records r WHERE r.term_id = n.term_id)`},
	}
	for _, t := range recordValueTables {
		steps = append(steps,
			struct{ what, query string }{"deleting the values of deleted nodes in " + t,
				`DELETE FROM ` + t + ` WHERE record_id IS NULL
				AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.id = ` + t + `.node_id)`},
			struct{ what, query string }{"pointing the values of " + t + " at the records",
				`UPDATE ` + t + ` SET record_id = node_id WHERE record_id IS NULL`})
	}
	for _, s := range steps {
		if _, err := env.DB.ExecContext(ctx, s.query); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
	}
	if err := recordsCounter(ctx, env, margin); err != nil {
		return fmt.Errorf("setting the records' counter: %w", err)
	}
	return nil
}

// recordsCounter sets the records' next number margin past the nodes'
// next one (their counter: a deleted last node's number isn't given
// again), never lower than it is or than a number taken.
func recordsCounter(ctx context.Context, env Env, margin int) error {
	conn, err := env.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if env.Dialect == sqldialect.Postgres {
		// A sequence's last number (NULL - none given yet); the next is
		// the one after the number set.
		_, err := conn.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence('field_records', 'id'), GREATEST(
			COALESCE(pg_sequence_last_value(pg_get_serial_sequence('nodes', 'id')::regclass), 0) + $1,
			COALESCE(pg_sequence_last_value(pg_get_serial_sequence('field_records', 'id')::regclass), 0),
			(SELECT COALESCE(MAX(id), 0) FROM nodes), (SELECT COALESCE(MAX(id), 0) FROM field_records), 1))`, margin)
		return err
	}
	// MySQL's AUTO_INCREMENTs, read fresh (information_schema keeps them
	// cached otherwise); ALTER TABLE takes no parameters, the number is
	// ours.
	if _, err := conn.ExecContext(ctx, `SET SESSION information_schema_stats_expiry = 0`); err != nil {
		return err
	}
	next := map[string]int64{}
	for _, table := range []string{"nodes", "field_records"} {
		var n sql.NullInt64
		if err := conn.QueryRowContext(ctx, `SELECT AUTO_INCREMENT FROM information_schema.TABLES
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`, table).Scan(&n); err != nil {
			return err
		}
		next[table] = max(n.Int64, 1)
	}
	var largest sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GREATEST((SELECT COALESCE(MAX(id), 0) FROM nodes), (SELECT COALESCE(MAX(id), 0) FROM field_records))`).Scan(&largest); err != nil {
		return err
	}
	want := max(next["nodes"]+int64(margin), next["field_records"], largest.Int64+1)
	if want == next["field_records"] {
		return nil
	}
	_, err = conn.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE field_records AUTO_INCREMENT = %d`, want))
	return err
}
