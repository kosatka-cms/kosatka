//go:build dbintegration

package database_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// A list of content: published items not on moderation (or those in the
// statuses asked for), of the types asked for, not a components field's, not
// in the trash, none the visitor may not view - in the count too; each
// condition narrows it, the sort orders it, the limit and offset page it.
func TestContentIDs(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		seedRow(t, db, `INSERT INTO users (id, username, slug, password_hash) VALUES (2, 'bob', 'bob', '')`)
		client := entClient(db)
		repo, _, fields, roleFields := filmsFixture(ctx, t, client)
		ids := films(ctx, t, db, repo, fields, roleFields)
		ivan, err := repo.Create(ctx, &entity.DynamicContent{Node: entity.Node{Title: "Ivan", Slug: "film/Ivan", Status: 1, CreatedBy: entity.User{ID: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		set := func(query string, args ...any) {
			t.Helper()
			if _, err := db.DB.Exec(db.Dialect.Rebind(query), args...); err != nil {
				t.Fatal(err)
			}
		}
		day := func(s string) time.Time {
			d, _ := time.Parse(time.DateOnly, s)
			return d
		}
		ids["Ivan"] = ivan.Node.ID
		set(`UPDATE nodes SET on_moderation = 1 WHERE id = ?`, ivan.Node.ID)
		set(`UPDATE nodes SET promote = ?, langcode = 'en', created_at = ?, updated_at = ? WHERE id = ?`, true, day("2026-01-01"), day("2026-03-01"), ids["Solaris"])
		set(`UPDATE nodes SET sticky = ?, langcode = 'ru', created_at = ?, updated_at = ? WHERE id = ?`, true, day("2026-02-01"), day("2026-02-15"), ids["Stalker"])
		set(`UPDATE nodes SET created_by = 2, created_at = ?, updated_at = ? WHERE id = ?`, day("2026-01-15"), day("2026-01-15"), ids["Nostalghia"])
		now := time.Now()
		vocab, err := client.TaxonomyVocabulary.Create().SetName("Tags").SetSlug("tags").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		zone, err := client.TaxonomyTermData.Create().SetName("zone").SetSlug("tags/zone").SetVid(vocab.ID).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.NewTaxonomyRepository(client).UpdateNodeTerms(ctx, ids["Stalker"], []int{zone.ID}); err != nil {
			t.Fatal(err)
		}

		nodes := database.NewNodeRepository(client)
		guest := entity.WithContentVisitor(ctx, entity.ContentVisitor{ItemRoles: true})
		editor := entity.WithContentVisitor(ctx, entity.ContentVisitor{ItemRoles: true, Roles: []string{"editor"}})
		yes, no := true, false
		films := []string{"film"}
		for _, c := range []struct {
			name  string
			ctx   context.Context
			q     entity.ContentQuery
			want  []string
			total int
		}{
			{"the newest first", guest, entity.ContentQuery{Types: films}, []string{"Stalker", "Solaris"}, 2},
			{"a field set's items aren't", guest, entity.ContentQuery{Types: []string{"film", "role"}}, []string{"Stalker", "Solaris"}, 2},
			{"by title, the second page of one", guest, entity.ContentQuery{Types: films, Sort: []entity.ContentSort{{Field: entity.ContentSortTitle}}, Limit: 1, Offset: 1}, []string{"Stalker"}, 2},
			{"an offset alone", guest, entity.ContentQuery{Types: films, Offset: 1}, []string{"Solaris"}, 2},
			{"the oldest change first", guest, entity.ContentQuery{Types: films, Sort: []entity.ContentSort{{Field: entity.ContentSortUpdated}}}, []string{"Stalker", "Solaris"}, 2},
			{"with a term", guest, entity.ContentQuery{Types: films, TermIDs: []int{zone.ID}}, []string{"Stalker"}, 1},
			{"in a language", guest, entity.ContentQuery{Types: films, Langcode: "en"}, []string{"Solaris"}, 1},
			{"promoted", guest, entity.ContentQuery{Types: films, Promote: &yes}, []string{"Solaris"}, 1},
			{"not sticky", guest, entity.ContentQuery{Types: films, Sticky: &no}, []string{"Solaris"}, 1},
			{"changed since", guest, entity.ContentQuery{Types: films, UpdatedSince: day("2026-02-20")}, []string{"Solaris"}, 1},
			{"these", guest, entity.ContentQuery{Types: films, IDs: []int{ids["Solaris"], ids["Mirror"], ids["Sacrifice"], ivan.Node.ID}}, []string{"Solaris"}, 1},
			{"an author's the guest may not view", guest, entity.ContentQuery{Types: films, AuthorID: 2}, nil, 0},
			{"an author's", editor, entity.ContentQuery{Types: films, AuthorID: 2}, []string{"Nostalghia"}, 1},
			{"an editor's", editor, entity.ContentQuery{Types: films}, []string{"Stalker", "Nostalghia", "Solaris"}, 3},
			{"a hidden type", entity.WithContentVisitor(ctx, entity.ContentVisitor{HiddenTypes: films}), entity.ContentQuery{Types: films}, nil, 0},
			{"no type", guest, entity.ContentQuery{}, nil, 0},
			{"drafts", editor, entity.ContentQuery{Types: films, Statuses: []entity.ContentStatus{entity.ContentStatusDraft}}, []string{"Mirror"}, 1},
			{"on moderation", editor, entity.ContentQuery{Types: films, Statuses: []entity.ContentStatus{entity.ContentStatusModeration}}, []string{"Ivan"}, 1},
			{"published and drafts, by title", editor, entity.ContentQuery{Types: films, Statuses: []entity.ContentStatus{entity.ContentStatusPublished, entity.ContentStatusDraft},
				Sort: []entity.ContentSort{{Field: entity.ContentSortTitle}}}, []string{"Mirror", "Nostalghia", "Solaris", "Stalker"}, 4},
			{"every status but the trash", editor, entity.ContentQuery{Types: films, Statuses: entity.ContentStatuses, Sort: []entity.ContentSort{{Field: entity.ContentSortTitle}}},
				[]string{"Ivan", "Mirror", "Nostalghia", "Solaris", "Stalker"}, 5},
			{"an unknown status", editor, entity.ContentQuery{Types: films, Statuses: []entity.ContentStatus{"deleted"}}, nil, 0},
		} {
			got, total, err := nodes.ContentIDs(c.ctx, c.q)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			want := []int{}
			for _, title := range c.want {
				want = append(want, ids[title])
			}
			if !slices.Equal(got, want) || total != c.total {
				t.Errorf("%s: %v of %d, want %v (%v) of %d", c.name, got, total, want, c.want, c.total)
			}
		}
	})
}
