//go:build dbintegration

package migrations_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestComponentRecordsStep - the components field's items, nodes of
// their set with a record of their number, become records standing in
// their content item's, naming their set; a row the older binary wrote
// to field_value_block alone is copied first; an item out of every field
// or of a set no longer there goes with its node; the items' nodes go,
// their words for the search with them. Run twice it changes nothing
// more; the file after it applies, and deleting the content item takes
// its components and their values.
func TestComponentRecordsStep(t *testing.T) {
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
		apply := func(upTo string) {
			t.Helper()
			for len(files) > 0 && (upTo == "" || files[0].Version < upTo) {
				if err := r.Apply(ctx, migrations.CoreSet, files[0]); err != nil {
					t.Fatal(err)
				}
				files = files[1:]
			}
		}
		now := time.Now().UTC().Truncate(time.Second)
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.DB.ExecContext(ctx, db.Dialect.Rebind(query), args...); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
		}
		ints := func(query string, args ...any) []int {
			t.Helper()
			rows, err := db.DB.QueryContext(ctx, db.Dialect.Rebind(query), args...)
			if err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			defer func() { _ = rows.Close() }()
			out := []int{}
			for rows.Next() {
				var n int
				if err := rows.Scan(&n); err != nil {
					t.Fatal(err)
				}
				out = append(out, n)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return out
		}

		// Film 1 with the roles 2, 3 and 5 (of the set "ghost", no
		// longer there) in its field, 4 out of every field, 6 written by
		// the older binary to field_value_block alone (2 there too).
		apply("20261215205930")
		exec("INSERT INTO users (id, username, slug, password_hash) VALUES (1, 'alice', 'alice', '')")
		exec("INSERT INTO content_types (id, machine_name, label, created_by, created_at, updated_at) VALUES (1, 'film', 'Film', 1, ?, ?)", now, now)
		exec("INSERT INTO content_types (id, machine_name, label, embedded, created_by, created_at, updated_at) VALUES (2, 'role', 'Role', ?, 1, ?, ?)", true, now, now)
		exec("INSERT INTO field_storages (id, machine_name, field_type, created_at, updated_at) VALUES (1, 'field_note', 'text', ?, ?), (2, 'field_cast', 'components', ?, ?)", now, now, now, now)
		for id, typ := range map[int]string{1: "film", 2: "role", 3: "role", 4: "role", 5: "ghost", 6: "role"} {
			exec("INSERT INTO nodes (id, type, title, status, created_at, updated_at) VALUES (?, ?, 'N', 1, ?, ?)", id, typ, now, now)
			exec("INSERT INTO field_records (id, node_id) VALUES (?, ?)", id, id)
			exec("INSERT INTO field_value_text (record_id, field_id, value) VALUES (?, 1, 'note')", id)
			exec("INSERT INTO search_words (nid, field_id, word) VALUES (?, 1, 'note')", id)
		}
		exec("UPDATE nodes SET parent_id = 1 WHERE id > 1")
		exec("INSERT INTO field_value_component (record_id, field_id, item_id, delta) VALUES (1, 2, 2, 0), (1, 2, 3, 1), (1, 2, 5, 2)")
		exec("INSERT INTO field_value_block (node_id, field_id, item_id, delta) VALUES (1, 2, 2, 0), (1, 2, 6, 3)")

		env := migrations.Env{DB: db.DB, Dialect: db.Dialect}
		for range 2 {
			if err := migrations.ComponentRecords(ctx, env); err != nil {
				t.Fatal(err)
			}
		}
		if got := ints("SELECT id FROM nodes ORDER BY id"); !reflect.DeepEqual(got, []int{1}) {
			t.Errorf("nodes %v, want [1]: the items' nodes gone", got)
		}
		if got := ints("SELECT id FROM field_records WHERE node_id = 1"); !reflect.DeepEqual(got, []int{1}) {
			t.Errorf("the film's record %v, want [1]", got)
		}
		if got := ints("SELECT id FROM field_records WHERE component_parent_id = 1 AND content_type_id = 2 AND node_id IS NULL ORDER BY id"); !reflect.DeepEqual(got, []int{2, 3, 6}) {
			t.Errorf("the film's components %v, want [2 3 6]", got)
		}
		if got := ints("SELECT id FROM field_records ORDER BY id"); !reflect.DeepEqual(got, []int{1, 2, 3, 6}) {
			t.Errorf("records %v, want [1 2 3 6]: 4 (in no field) and 5 (no set) gone", got)
		}
		if got := ints("SELECT item_id FROM field_value_component WHERE record_id = 1 ORDER BY delta"); !reflect.DeepEqual(got, []int{2, 3, 6}) {
			t.Errorf("the film's field %v, want [2 3 6]", got)
		}
		if got := ints("SELECT record_id FROM field_value_text ORDER BY record_id"); !reflect.DeepEqual(got, []int{1, 2, 3, 6}) {
			t.Errorf("text values of %v, want [1 2 3 6]", got)
		}
		if got := ints("SELECT nid FROM search_words ORDER BY nid"); !reflect.DeepEqual(got, []int{1}) {
			t.Errorf("search words of %v, want [1]", got)
		}

		// The file after it: parent_id goes; the film takes its
		// components with it.
		apply("")
		exec("DELETE FROM nodes WHERE id = 1")
		for _, table := range []string{"field_records", "field_value_component", "field_value_text"} {
			if got := ints("SELECT COUNT(*) FROM " + table); !reflect.DeepEqual(got, []int{0}) {
				t.Errorf("%s: %v rows after deleting the film, want 0", table, got)
			}
		}
	})
}
