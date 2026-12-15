package migrations

import (
	"context"
	"fmt"
)

// A components field's items become field records of their own: an item
// was a node of its field set (nodes.parent_id - the node holding it)
// with a record of its number (node_id); now that record stands in the
// content item's (component_parent_id) and names its set
// (content_type_id), and the node goes. The files around the step:
//
//   - component_records_keys (changes, after the restart: the older
//     binary reads the items as nodes): nodes.parent_id loses its
//     foreign key and its index;
//   - componentRecords, after the restart: the items turned into
//     records;
//   - component_records_done: nodes.parent_id dropped.
func init() {
	RegisterUpdate(CoreSet, Update{Version: "20261215205930", Description: "component_records", Run: componentRecords})
}

// componentRecords, in one transaction:
//
//   - the rows of field_value_block the older binary wrote before the
//     restart (its components fields' table till 0.2.6) copied to
//     field_value_component, as the components_field step did: the
//     item's node is deleted below, the old row with it;
//   - each item's record (of its node's number) made the item's: the
//     record it stands in, its set - an item out of every field (its
//     row gone) or of a set no longer there, which no page shows, is
//     left as it is;
//   - the items' nodes deleted: a record made the item's keeps its
//     values, any other goes with its node, its values with it.
//
// Run again it does nothing: no node has a parent any more.
func componentRecords(ctx context.Context, env Env) error {
	tx, err := env.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	steps := []struct{ what, query string }{
		{"copying the components the older binary wrote", `INSERT INTO field_value_component (record_id, field_id, item_id, delta)
SELECT b.node_id, b.field_id, b.item_id, b.delta FROM field_value_block b
WHERE NOT EXISTS (SELECT 1 FROM field_value_component c WHERE c.item_id = b.item_id)
  AND EXISTS (SELECT 1 FROM field_records r WHERE r.id = b.node_id)
  AND EXISTS (SELECT 1 FROM field_records r WHERE r.id = b.item_id)`},
		{"turning the components into records", `UPDATE field_records SET
  component_parent_id = (SELECT c.record_id FROM field_value_component c WHERE c.item_id = field_records.id),
  content_type_id = (SELECT ct.id FROM nodes n JOIN content_types ct ON ct.machine_name = n.type WHERE n.id = field_records.id),
  node_id = NULL
WHERE node_id IN (SELECT id FROM nodes WHERE parent_id > 0)
  AND EXISTS (SELECT 1 FROM field_value_component c WHERE c.item_id = field_records.id)
  AND EXISTS (SELECT 1 FROM nodes n JOIN content_types ct ON ct.machine_name = n.type WHERE n.id = field_records.id)`},
		{"deleting the components' nodes", `DELETE FROM nodes WHERE parent_id > 0`},
	}
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s.query); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
	}
	return tx.Commit()
}
