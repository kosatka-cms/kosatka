//go:build dbintegration

package migrations_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestFieldRecordsSteps - the values move from the nodes to their field
// records over a deploy: before the restart (fillFieldRecords) each node
// gets a record of its number - a term's node a record of its term and
// vocabulary's set - the value rows point at them and the records'
// counter goes past every number a node had (a deleted last node's
// too); after it (moveTermRecords) what the older binary wrote meanwhile
// is moved the same way, a value of a node deleted meanwhile is dropped,
// the terms' nodes go. Each step run twice changes nothing more; the
// files after them apply.
func TestFieldRecordsSteps(t *testing.T) {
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
		// insert - a row's new number (the table's counter).
		insert := func(query string, args ...any) int {
			t.Helper()
			if db.Dialect == sqldialect.Postgres {
				var id int
				if err := db.DB.QueryRowContext(ctx, db.Dialect.Rebind(query+" RETURNING id"), args...).Scan(&id); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
				return id
			}
			res, err := db.DB.ExecContext(ctx, query, args...)
			if err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			id, err := res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			return int(id)
		}
		node := func(typ string) int {
			t.Helper()
			return insert("INSERT INTO nodes (type, title, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", typ, "N", 1, now, now)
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
			return out
		}

		// What a site has before the deploy: content, a component of it,
		// a term's record (a node of its vocabulary's set), their values;
		// a last node deleted.
		apply("20261215184600")
		exec("INSERT INTO users (id, username, slug, password_hash) VALUES (1, 'alice', 'alice', '')")
		exec("INSERT INTO taxonomy_vocabulary (id, name, slug) VALUES (1, 'Woods', 'woods')")
		exec("INSERT INTO taxonomy_term_data (id, vid, name, slug, weight) VALUES (1, 1, 'Oak', 'woods/oak', 0), (2, 1, 'Pine', 'woods/pine', 0)")
		exec("INSERT INTO content_types (id, machine_name, label, created_by, created_at, updated_at) VALUES (1, 'film', 'Film', 1, ?, ?)", now, now)
		exec("INSERT INTO content_types (id, machine_name, label, embedded, vocabulary_id, created_by, created_at, updated_at) VALUES (2, 'vocabulary_woods', 'Woods', ?, 1, 1, ?, ?)", true, now, now)
		exec("INSERT INTO field_storages (id, machine_name, field_type, created_at, updated_at) VALUES (1, 'field_note', 'text', ?, ?), (2, 'field_cast', 'components', ?, ?)", now, now, now, now)
		film, role, oak := node("film"), node("role"), node("vocabulary_woods")
		gone := node("film")
		exec("UPDATE nodes SET parent_id = ? WHERE id = ?", film, role)
		exec("UPDATE nodes SET term_id = 1 WHERE id = ?", oak)
		exec("DELETE FROM nodes WHERE id = ?", gone)
		exec("INSERT INTO field_value_text (node_id, field_id, value) VALUES (?, 1, 'Film note'), (?, 1, 'Role note'), (?, 1, 'Strong')", film, role, oak)
		exec("INSERT INTO field_value_component (node_id, field_id, item_id, delta) VALUES (?, 2, ?, 0)", film, role)

		env := migrations.Env{DB: db.DB, Dialect: db.Dialect}
		records := func() map[int][3]int { // id -> node, term, set
			t.Helper()
			rows, err := db.DB.QueryContext(ctx, `SELECT id, COALESCE(node_id, 0), COALESCE(term_id, 0), COALESCE(content_type_id, 0)
				FROM field_records WHERE node_id IS NOT NULL OR term_id IS NOT NULL ORDER BY id`)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = rows.Close() }()
			out := map[int][3]int{}
			for rows.Next() {
				var id, n, term, set int
				if err := rows.Scan(&id, &n, &term, &set); err != nil {
					t.Fatal(err)
				}
				out[id] = [3]int{n, term, set}
			}
			return out
		}
		unmoved := func() int {
			t.Helper()
			n := 0
			for _, table := range []string{"field_value_text", "field_value_component"} {
				n += len(ints("SELECT 1 FROM " + table + " WHERE record_id IS NULL OR record_id <> node_id"))
			}
			return n
		}
		for run := 1; run <= 2; run++ {
			if err := migrations.FillFieldRecords(ctx, env); err != nil {
				t.Fatalf("before the restart, run %d: %v", run, err)
			}
			want := map[int][3]int{film: {film, 0, 0}, role: {role, 0, 0}, oak: {0, 1, 2}}
			if got := records(); !reflect.DeepEqual(got, want) {
				t.Errorf("run %d: records %v, want %v", run, got, want)
			}
			if n := unmoved(); n != 0 {
				t.Errorf("run %d: %d values not of their node's record", run, n)
			}
		}
		// The next number: past the deleted node's.
		next := insert("INSERT INTO field_records (content_type_id) VALUES (NULL)")
		if next <= gone {
			t.Errorf("the records' next number %d, want past the deleted node %d", next, gone)
		}
		exec("DELETE FROM field_records WHERE id = ?", next)

		// Before the restart the older binary still writes: a node and its
		// value, a term's record; the new one after it writes records alone
		// (the nodes' keys of the values dropped), a node it adds deleted
		// with a value of the older binary's.
		later := node("film")
		exec("INSERT INTO field_value_text (node_id, field_id, value) VALUES (?, 1, 'Later')", later)
		pine := node("vocabulary_woods")
		exec("UPDATE nodes SET term_id = 2 WHERE id = ?", pine)
		exec("INSERT INTO field_value_text (node_id, field_id, value) VALUES (?, 1, 'Soft')", pine)
		apply("20261215184700")
		fresh := insert("INSERT INTO field_records (content_type_id) VALUES (NULL)")
		exec("INSERT INTO nodes (id, type, title, status, created_at, updated_at) VALUES (?, 'film', 'N', 1, ?, ?)", fresh, now, now)
		exec("UPDATE field_records SET node_id = id WHERE id = ?", fresh)
		exec("INSERT INTO field_value_text (record_id, field_id, value) VALUES (?, 1, 'Fresh')", fresh)
		dropped := node("film")
		exec("INSERT INTO field_value_text (node_id, field_id, value) VALUES (?, 1, 'Dropped')", dropped)
		exec("DELETE FROM nodes WHERE id = ?", dropped)

		for run := 1; run <= 2; run++ {
			if err := migrations.MoveTermRecords(ctx, env); err != nil {
				t.Fatalf("after the restart, run %d: %v", run, err)
			}
			want := map[int][3]int{film: {film, 0, 0}, role: {role, 0, 0}, oak: {0, 1, 2}, later: {later, 0, 0}, pine: {0, 2, 2}, fresh: {fresh, 0, 0}}
			if got := records(); !reflect.DeepEqual(got, want) {
				t.Errorf("run %d: records %v, want %v", run, got, want)
			}
			if got := ints("SELECT id FROM nodes WHERE term_id IS NOT NULL"); len(got) != 0 {
				t.Errorf("run %d: the terms' nodes %v left", run, got)
			}
			values := ints("SELECT record_id FROM field_value_text ORDER BY record_id")
			if want := []int{film, role, oak, later, pine, fresh}; !reflect.DeepEqual(values, want) {
				t.Errorf("run %d: text values of %v, want %v", run, values, want)
			}
		}
		if next := insert("INSERT INTO field_records (content_type_id) VALUES (NULL)"); next <= dropped {
			t.Errorf("the records' next number %d, want past the nodes' %d", next, dropped)
		}
		exec("DELETE FROM field_records WHERE node_id IS NULL AND term_id IS NULL AND component_parent_id IS NULL")

		// The rest of the step's files: node_id goes, record_id is
		// required; a term's values go with it, a node's with it.
		apply("20261215205908")
		exec("DELETE FROM taxonomy_term_data WHERE id = 2")
		exec("DELETE FROM nodes WHERE id = ?", later)
		if got, want := ints("SELECT record_id FROM field_value_text ORDER BY record_id"), []int{film, role, oak, fresh}; !reflect.DeepEqual(got, want) {
			t.Errorf("after deleting a term and a node: text values of %v, want %v", got, want)
		}
		if got := ints("SELECT item_id FROM field_value_component WHERE record_id = ?", film); !reflect.DeepEqual(got, []int{role}) {
			t.Errorf("the film's components %v, want [%d]", got, role)
		}
	})
}
