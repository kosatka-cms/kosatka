//go:build dbintegration

package migrations_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestRenameBlocksField - a "blocks" field becomes "components", its
// block_types setting component_types (another setting kept, another
// field type untouched), and its rows move to field_value_component,
// one already there not copied twice; a second run changes nothing and
// copies only the rows added to field_value_block since. The schema is
// the step's: the files up to it.
func TestRenameBlocksField(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		r := migrations.Runner{DB: db.DB, Dialect: db.Dialect}
		if err := r.EnsureTable(ctx); err != nil {
			t.Fatal(err)
		}
		files, err := migrations.Files(db.Dialect, migrations.CoreSet)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.Version > "20261215164200" {
				break
			}
			if err := r.Apply(ctx, migrations.CoreSet, f); err != nil {
				t.Fatal(err)
			}
		}
		now := time.Now().UTC().Truncate(time.Second)
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.DB.ExecContext(ctx, db.Dialect.Rebind(query), args...); err != nil {
				t.Fatal(err)
			}
		}
		exec("INSERT INTO field_storages (id, machine_name, field_type, config, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
			1, "field_cast", "blocks", `{"block_types":["role"],"max":3}`, now, now)
		exec("INSERT INTO field_storages (id, machine_name, field_type, config, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
			2, "field_note", "text", `{"block_types":["kept"]}`, now, now)
		for id, typ := range map[int]string{1: "film", 2: "role", 3: "role", 4: "role"} {
			exec("INSERT INTO nodes (id, type, title, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)", id, typ, "N", 1, now, now)
		}
		exec("UPDATE nodes SET parent_id = ? WHERE id > ?", 1, 1)
		exec("INSERT INTO field_value_block (node_id, field_id, item_id, delta) VALUES (?, ?, ?, ?)", 1, 1, 2, 0)
		exec("INSERT INTO field_value_block (node_id, field_id, item_id, delta) VALUES (?, ?, ?, ?)", 1, 1, 3, 1)
		exec("INSERT INTO field_value_component (node_id, field_id, item_id, delta) VALUES (?, ?, ?, ?)", 1, 1, 3, 1)

		env := migrations.Env{DB: db.DB, Dialect: db.Dialect}
		check := func(run int, wantItems []int) {
			t.Helper()
			wantTypes := map[int]string{1: "components", 2: "text"}
			wantConfigs := map[int]map[string]any{1: {"component_types": []any{"role"}, "max": float64(3)}, 2: {"block_types": []any{"kept"}}}
			for id, want := range wantTypes {
				var typ string
				var raw []byte
				if err := db.DB.QueryRowContext(ctx, db.Dialect.Rebind("SELECT field_type, config FROM field_storages WHERE id = ?"), id).Scan(&typ, &raw); err != nil {
					t.Fatal(err)
				}
				var config map[string]any
				if err := json.Unmarshal(raw, &config); err != nil {
					t.Fatal(err)
				}
				if typ != want || !reflect.DeepEqual(config, wantConfigs[id]) {
					t.Errorf("run %d, field %d: %s %v, want %s %v", run, id, typ, config, want, wantConfigs[id])
				}
			}
			rows, err := db.DB.QueryContext(ctx, "SELECT item_id FROM field_value_component WHERE node_id = 1 AND field_id = 1 ORDER BY delta, item_id")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = rows.Close() }()
			var items []int
			for rows.Next() {
				var id int
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				items = append(items, id)
			}
			if !reflect.DeepEqual(items, wantItems) {
				t.Errorf("run %d: components %v, want %v", run, items, wantItems)
			}
		}
		if err := migrations.RenameBlocksField(ctx, env); err != nil {
			t.Fatal(err)
		}
		check(1, []int{2, 3})
		// What an older binary writes before the restart: copied next time.
		exec("INSERT INTO field_value_block (node_id, field_id, item_id, delta) VALUES (?, ?, ?, ?)", 1, 1, 4, 2)
		if err := migrations.RenameBlocksField(ctx, env); err != nil {
			t.Fatal(err)
		}
		check(2, []int{2, 3, 4})
	})
}
