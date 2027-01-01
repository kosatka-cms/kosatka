//go:build dbintegration

package database_test

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

func TestCommentCountsAndFieldUsage(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		client := entClient(db)
		seedUser(t, db)

		seedNode(t, db, 1, "article", "A", "a")
		seedNode(t, db, 2, "article", "B", "b")
		seedRow(t, db, `INSERT INTO comments (id, nid, content, created_by, status) VALUES (1, 1, 'x', 1, 1)`)
		seedRow(t, db, `INSERT INTO comments (id, nid, content, created_by, status, parent_id) VALUES (2, 1, 'reply', 1, 1, 1), (3, 2, 'y', 1, 1, NULL), (4, 2, 'hidden', 1, 0, NULL)`)
		comments := database.NewCommentRepository(client)
		if got, err := comments.CountByNodeIDs(ctx, []int{1, 2, 3}, 1, false); err != nil || !reflect.DeepEqual(got, map[int]int{1: 2, 2: 1}) {
			t.Errorf("comment counts: %+v %v", got, err)
		}
		if got, err := comments.CountByNodeIDs(ctx, []int{1, 2}, 1, true); err != nil || !reflect.DeepEqual(got, map[int]int{1: 1, 2: 1}) {
			t.Errorf("root comment counts: %+v %v", got, err)
		}

		seedRow(t, db, `INSERT INTO field_storages (id, machine_name, field_type, created_at, updated_at) VALUES (3, 'tags', 'taxonomy', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
		seedRow(t, db, `INSERT INTO seo_rules (content_type, field_storage_id, term_ids, title_template, description_template, weight, created_at, updated_at) VALUES ('news', 3, '', '', '', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
		if u, err := database.NewContentTypeRepository(client).FieldStorageUsage(ctx, 3); err != nil || u.SEORules != 1 || u.Removable() {
			t.Errorf("field storage usage: %+v %v", u, err)
		}
	})
}

// TestCommentListsPublicNodesOnly - the public comment lists (the recent
// comments page and block) leave out the comments on unpublished content,
// content on moderation, content of an excluded type (a disabled
// module's) and of a type nothing serves (a module missing from the
// binary).
func TestCommentListsPublicNodesOnly(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		seedRow(t, db, `INSERT INTO content_types (id, machine_name, label, created_by, created_at, updated_at) VALUES (1, 'article', 'Article', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP), (2, 'note', 'Note', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
		seedNode(t, db, 1, "article", "Public", "public")
		seedNode(t, db, 2, "article", "Draft", "draft")
		seedNode(t, db, 3, "article", "Waiting", "waiting")
		seedNode(t, db, 4, "note", "Excluded", "excluded")
		seedNode(t, db, 5, "gone_topic", "Gone", "gone")
		seedRow(t, db, `UPDATE nodes SET status = 0 WHERE id = 2`)
		seedRow(t, db, `UPDATE nodes SET on_moderation = 1 WHERE id = 3`)
		seedRow(t, db, `INSERT INTO comments (id, nid, content, created_by, status) VALUES (1, 1, 'a', 1, 1), (2, 2, 'b', 1, 1), (3, 3, 'c', 1, 1), (4, 4, 'd', 1, 1), (5, 5, 'e', 1, 1)`)
		comments := database.NewCommentRepository(entClient(db))

		recent, total, err := comments.ListRecentPublished(ctx, 1, []string{"note"}, 10, 0)
		if err != nil || total != 1 || len(recent) != 1 || recent[0].ID != 1 {
			t.Errorf("recent: %d %+v %v", total, recent, err)
		}
		latest, err := comments.GetLatestComments(ctx, 10, 1, []string{"note"})
		if err != nil || len(latest) != 1 || latest[0].ID != 1 {
			t.Errorf("latest: %+v %v", latest, err)
		}
	})
}

// seedReplyChain inserts comments first..last on node nid, each a reply
// to the one before (first - a reply to parent, 0 - a root comment), by
// user author.
func seedReplyChain(t *testing.T, db testdb.DB, nid, parent, first, last, author int) {
	t.Helper()
	var rows []string
	for id := first; id <= last; id++ {
		p := "NULL"
		if id > first {
			p = strconv.Itoa(id - 1)
		} else if parent != 0 {
			p = strconv.Itoa(parent)
		}
		rows = append(rows, fmt.Sprintf("(%d, %d, 'reply', %d, 1, %s)", id, nid, author, p))
	}
	seedRow(t, db, `INSERT INTO comments (id, nid, content, created_by, status, parent_id) VALUES `+strings.Join(rows, ", "))
}

// commentIDs - the ids of the comments left, in order.
func commentIDs(t *testing.T, db testdb.DB) []int {
	t.Helper()
	rows, err := db.DB.Query(`SELECT id FROM comments ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// TestDeleteDeepReplyChains - a comment, a node and a user go with every
// reply under their comments however deep the chain: MySQL stops an ON
// DELETE CASCADE 15 levels deep (error 3008), so no delete may leave the
// replies to the parent_id cascade.
func TestDeleteDeepReplyChains(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		client := entClient(db)
		seedUser(t, db)
		seedRow(t, db, `INSERT INTO users (id, username, slug, password_hash, email) VALUES (2, 'boris', 'users/boris', '', 'boris@example.com')`)
		for id := 1; id <= 3; id++ {
			seedNode(t, db, id, "article", fmt.Sprintf("Article %d", id), fmt.Sprintf("article-%d", id))
		}
		comments := database.NewCommentRepository(client)

		// A comment: its chain of 35 replies and a branch off it go, the
		// comments above it and another thread stay.
		seedReplyChain(t, db, 1, 0, 1, 40, 1)
		seedReplyChain(t, db, 1, 20, 41, 60, 1)
		seedReplyChain(t, db, 1, 0, 70, 70, 1)
		if err := comments.Delete(ctx, 5); err != nil {
			t.Fatalf("deleting a comment with 35 levels of replies: %v", err)
		}
		if got := commentIDs(t, db); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 70}) {
			t.Fatalf("after deleting comment 5: %v", got)
		}
		if err := comments.Delete(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if err := comments.Delete(ctx, 70); err != nil {
			t.Fatal(err)
		}

		// A node: its comments with their 40-deep chains.
		seedReplyChain(t, db, 2, 0, 101, 140, 1)
		seedReplyChain(t, db, 2, 110, 141, 170, 2)
		if err := database.NewNodeDeleteRepository(db.DB).DeleteNode(ctx, 2); err != nil {
			t.Fatalf("deleting a node with 40 levels of comments: %v", err)
		}
		if got := commentIDs(t, db); len(got) != 0 {
			t.Fatalf("after deleting node 2: %v", got)
		}

		// A user: their comments go with the others' replies under them;
		// their comment deep in another's thread goes with its own
		// replies only.
		seedReplyChain(t, db, 3, 0, 201, 201, 2)
		seedReplyChain(t, db, 3, 201, 202, 240, 1)
		seedReplyChain(t, db, 3, 0, 250, 259, 1)
		seedReplyChain(t, db, 3, 259, 260, 260, 2)
		seedReplyChain(t, db, 3, 260, 261, 290, 1)
		seedReplyChain(t, db, 3, 280, 291, 291, 2)
		seedReplyChain(t, db, 3, 291, 292, 320, 1)
		users := database.NewUserRepository(client.User, database.NewUserFieldRepository(db.DB))
		if err := users.Delete(ctx, 2); err != nil {
			t.Fatalf("deleting a user with 40 levels of replies to their comments: %v", err)
		}
		want := []int{}
		for id := 250; id <= 259; id++ {
			want = append(want, id)
		}
		if got := commentIDs(t, db); !reflect.DeepEqual(got, want) {
			t.Fatalf("after deleting user 2: %v", got)
		}
	})
}
