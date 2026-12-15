package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func init() {
	RegisterUpdate(CoreSet, Update{Version: "20261215164200", Description: "components_field", Run: renameBlocksField})
}

// renameBlocksField - the composite field "blocks" is "components" now:
// its type in field_storages, its setting block_types (the field sets of
// its items) is component_types, and its values move from
// field_value_block to field_value_component (copyComponentRows). The
// old table stays for one release: an older binary still running while
// the migrations apply before the restart writes there; the next release
// copies what it wrote and drops it. That binary doesn't know the type
// "components": for that minute it leaves such a field's values out.
func renameBlocksField(ctx context.Context, env Env) error {
	tx, err := env.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("renaming the blocks fields: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, env.Dialect.Rebind("UPDATE field_storages SET field_type = ? WHERE field_type = ?"), "components", "blocks"); err != nil {
		return fmt.Errorf("renaming the blocks fields' type: %w", err)
	}
	configs, err := componentConfigs(ctx, tx, env)
	if err != nil {
		return err
	}
	for id, config := range configs {
		if _, err := tx.ExecContext(ctx, env.Dialect.Rebind("UPDATE field_storages SET config = ? WHERE id = ?"), config, id); err != nil {
			return fmt.Errorf("renaming the setting of field %d: %w", id, err)
		}
	}
	if err := copyComponentRows(ctx, tx, env); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("renaming the blocks fields: %w", err)
	}
	return nil
}

// componentConfigs - the settings of the components fields still having
// block_types, with it renamed component_types (one set already - kept as
// it is), as JSON by field ID.
func componentConfigs(ctx context.Context, tx *sql.Tx, env Env) (map[int]string, error) {
	rows, err := tx.QueryContext(ctx, env.Dialect.Rebind("SELECT id, config FROM field_storages WHERE field_type = ?"), "components")
	if err != nil {
		return nil, fmt.Errorf("loading the components fields' settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, fmt.Errorf("loading the components fields' settings: %w", err)
		}
		var config map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &config); err != nil {
				return nil, fmt.Errorf("reading the settings of field %d: %w", id, err)
			}
		}
		sets, ok := config["block_types"]
		if !ok {
			continue
		}
		delete(config, "block_types")
		if _, set := config["component_types"]; !set {
			config["component_types"] = sets
		}
		b, err := json.Marshal(config)
		if err != nil {
			return nil, fmt.Errorf("writing the settings of field %d: %w", id, err)
		}
		out[id] = string(b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("loading the components fields' settings: %w", err)
	}
	return out, nil
}

// copyComponentRows copies the rows of field_value_block that
// field_value_component doesn't have (by item_id: a component is in one
// place) - all of them the first time, what an older binary wrote since
// the next. A component deleted since is gone from both: its row in
// either goes with its node.
func copyComponentRows(ctx context.Context, tx *sql.Tx, env Env) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO field_value_component (node_id, field_id, item_id, delta)
SELECT b.node_id, b.field_id, b.item_id, b.delta FROM field_value_block b
WHERE NOT EXISTS (SELECT 1 FROM field_value_component c WHERE c.item_id = b.item_id)`); err != nil {
		return fmt.Errorf("copying the components to field_value_component: %w", err)
	}
	return nil
}
