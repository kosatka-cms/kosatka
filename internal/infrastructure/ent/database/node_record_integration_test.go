//go:build dbintegration

package database_test

import (
	"context"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldrecord"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestNodeRecord - a new node takes its number from its field record,
// bound to it (node_id of the same number), in a transaction too; a node
// that fails to go in (a slug taken) leaves no record; a number given is
// the record's too.
func TestNodeRecord(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		create := func(slug string) (int, error) {
			n, err := client.Node.Create().SetType("article").SetTitle("Harbour").SetSlug(slug).SetCreatedBy(1).Save(ctx)
			if err != nil {
				return 0, err
			}
			return n.ID, nil
		}
		bound := func(id int) {
			t.Helper()
			rec, err := client.FieldRecord.Get(ctx, id)
			if err != nil {
				t.Fatalf("the record of node %d: %v", id, err)
			}
			if rec.NodeID == nil || *rec.NodeID != id || rec.TermID != nil || rec.ComponentParentID != nil || rec.ContentTypeID != nil {
				t.Errorf("the record of node %d: node %v, term %v, component of %v, set %v", id, rec.NodeID, rec.TermID, rec.ComponentParentID, rec.ContentTypeID)
			}
		}
		first, err := create("article/harbour")
		if err != nil {
			t.Fatal(err)
		}
		bound(first)

		if _, err := create("article/harbour"); err == nil {
			t.Fatal("a second node of the slug went in")
		}
		if n, _ := client.FieldRecord.Query().Count(ctx); n != 1 {
			t.Errorf("%d records after a failed node, want 1", n)
		}

		tx, err := client.Tx(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n, err := tx.Node.Create().SetType("article").SetTitle("Pier").SetSlug("article/pier").SetCreatedBy(1).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		bound(n.ID)
		if n.ID <= first {
			t.Errorf("node %d after %d", n.ID, first)
		}

		given, err := client.Node.Create().SetID(n.ID + 10).SetType("article").SetTitle("Bay").SetSlug("article/bay").SetCreatedBy(1).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		bound(given.ID)
		if ids, _ := client.FieldRecord.Query().Where(fieldrecord.NodeIDIsNil()).IDs(ctx); len(ids) != 0 {
			t.Errorf("records of no owner %v", ids)
		}
	})
}
