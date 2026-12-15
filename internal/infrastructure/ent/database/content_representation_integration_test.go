//go:build dbintegration

package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/gorilla/sessions"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// filmsFixture - a field set "role" (a text field) and a type "film" with
// a components field of it, a text and a reference field; the films'
// repository, the factory of every type's and the films' fields by name.
func filmsFixture(ctx context.Context, t *testing.T, client *generated.Client) (*database.DynamicContentRepository, func(entity.ContentTypeDef, entity.FieldInstanceDefs) entity.DynamicContentRepository, map[string]entity.FieldInstanceDef, entity.FieldInstanceDefs) {
	t.Helper()
	types := database.NewContentTypeRepository(client)
	now := time.Now()
	typeOf := func(name string, embedded bool) int {
		ct, err := client.ContentTypeDef.Create().SetMachineName(name).SetLabel(name).SetStatus(1).SetEmbedded(embedded).
			SetCreatedBy(1).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return ct.ID
	}
	attach := func(typeID int, name string, ft entity.ContentTypeFieldType, config map[string]any) {
		st, err := client.FieldStorageDef.Create().SetMachineName(name).SetFieldType(string(ft)).SetConfig(config).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.FieldInstanceDef.Create().SetContentTypeID(typeID).SetFieldStorageID(st.ID).SetLabel(name).
			SetConfig(map[string]any{}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	role, film := typeOf("role", true), typeOf("film", false)
	attach(role, "field_character", entity.FieldTypeText, map[string]any{})
	attach(film, "field_cast", entity.FieldTypeComponents, map[string]any{"component_types": []any{"role"}})
	attach(film, "field_tagline", entity.FieldTypeText, map[string]any{})
	attach(film, "field_related", entity.FieldTypeReference, map[string]any{"multiple": true})
	roleFields, err := types.FieldsByContentTypeID(ctx, role)
	if err != nil {
		t.Fatal(err)
	}
	filmFields, err := types.FieldsByContentTypeID(ctx, film)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]entity.FieldInstanceDef{}
	for _, f := range filmFields {
		byName[f.MachineName] = f
	}
	factory := database.NewDynamicContentRepositoryFactory(client, types, database.NewTaxonomyRepository(client))
	repo := factory(entity.ContentTypeDef{ID: film, MachineName: "film"}, filmFields).(*database.DynamicContentRepository)
	return repo, factory, byName, roleFields
}

// films - Stalker (published, its cast and related films: Solaris and
// the draft Mirror), Solaris (published), Mirror (a draft), Nostalghia
// (published, for editors only) and Sacrifice (in the trash): their IDs
// by title.
func films(ctx context.Context, t *testing.T, db testdb.DB, repo *database.DynamicContentRepository, fields map[string]entity.FieldInstanceDef, roleFields entity.FieldInstanceDefs) map[string]int {
	t.Helper()
	ids := map[string]int{}
	create := func(title string, status int, viewRoles []string, values map[int]any) {
		dc, err := repo.Create(ctx, &entity.DynamicContent{
			Node:   entity.Node{Title: title, Slug: "film/" + title, Status: status, ViewRoles: viewRoles, CreatedBy: entity.User{ID: 1}},
			Values: values,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids[title] = dc.Node.ID
	}
	create("Solaris", 1, nil, map[int]any{fields["field_tagline"].ID: "The ocean"})
	create("Mirror", 0, nil, nil)
	create("Nostalghia", 1, []string{"editor"}, nil)
	create("Sacrifice", 1, nil, nil)
	create("Stalker", 1, nil, map[int]any{
		fields["field_tagline"].ID: "The zone",
		fields["field_related"].ID: []int{ids["Mirror"], ids["Solaris"]},
		fields["field_cast"].ID: []entity.Component{
			{Type: "role", Fields: roleFields, Values: map[int]any{roleFields[0].ID: "Stalker"}},
			{Type: "role", Fields: roleFields, Values: map[int]any{roleFields[0].ID: "Writer"}},
		},
	})
	if _, err := db.DB.Exec(db.Dialect.Rebind(`UPDATE nodes SET deleted_at = CURRENT_TIMESTAMP, deleted_by = 1 WHERE id = ?`), ids["Sacrifice"]); err != nil {
		t.Fatal(err)
	}
	return ids
}

// ByNodeIDs reads several items of the type as ByNodeID reads each, their
// components too; a missing one, another type's, one in the trash - absent.
func TestDynamicContentByNodeIDs(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		repo, _, fields, roleFields := filmsFixture(ctx, t, client)
		ids := films(ctx, t, db, repo, fields, roleFields)
		seedNode(t, db, 9001, "page", "A page", "a-page")

		got, err := repo.ByNodeIDs(ctx, []int{ids["Stalker"], ids["Solaris"], ids["Mirror"], ids["Sacrifice"], 9001, 404})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("ByNodeIDs: %d items, want Stalker, Solaris, Mirror", len(got))
		}
		for _, title := range []string{"Stalker", "Solaris", "Mirror"} {
			one, err := repo.ByNodeID(ctx, ids[title])
			if err != nil {
				t.Fatal(err)
			}
			batch := got[ids[title]]
			if batch == nil {
				t.Fatalf("%s: missing", title)
			}
			if !reflect.DeepEqual(batch.Values, one.Values) || !reflect.DeepEqual(batch.TextFormats, one.TextFormats) ||
				batch.Node.Title != one.Node.Title || batch.Node.CreatedBy.Username != one.Node.CreatedBy.Username {
				t.Errorf("%s: batch %+v\nwant %+v", title, batch, one)
			}
		}
		if cast := entity.Components(got[ids["Stalker"]].Values[fields["field_cast"].ID]); len(cast) != 2 || cast[1].Values[roleFields[0].ID] != "Writer" {
			t.Errorf("Stalker's cast: %+v", cast)
		}
	})
}

// The content representation on the store: a guest gets a published item
// with its components and the published content it names; a draft, an item
// for some roles only, one in the trash - not found; by its address too;
// several read together as each alone.
func TestContentRepresentationStore(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		repo, factory, fields, roleFields := filmsFixture(ctx, t, client)
		ids := films(ctx, t, db, repo, fields, roleFields)
		nodes := database.NewNodeRepository(client)
		s := service.NewContentRepresentation(service.ContentRepresentationDeps{
			Auth:         service.NewAuthService(nil, sessions.CookieStore{}, nil),
			ContentTypes: database.NewContentTypeRepository(client),
			Dynamic:      factory,
			Nodes:        nodes,
			Refs: service.FieldRefSources{Files: database.NewFileRepository(client.File), Terms: database.NewTaxonomyRepository(client),
				Users: database.NewUserRepository(client.User, database.NewUserFieldRepository(db.DB)), Nodes: nodes},
			TextFormats: database.NewTextFormatRepository(client),
			ImageStyles: database.NewImageStyleRepository(client),
		})
		opts := service.RepresentOptions{BaseURL: "https://example.com"}

		stalker, err := s.Node(ctx, ids["Stalker"], opts)
		if err != nil {
			t.Fatal(err)
		}
		if stalker.URL != "https://example.com/film/Stalker" || stalker.Author == nil || stalker.Author.Name != "alice" || stalker.Fields["field_tagline"] != "The zone" {
			t.Errorf("Stalker: %+v", stalker)
		}
		related, _ := stalker.Fields["field_related"].([]entity.ItemReference)
		if len(related) != 1 || related[0].Title != "Solaris" {
			t.Errorf("Stalker's related films: %+v, want Solaris only (Mirror is a draft)", related)
		}
		cast, _ := stalker.Fields["field_cast"].([]entity.ItemComponent)
		if len(cast) != 2 || cast[0].Type != "role" || cast[1].Fields["field_character"] != "Writer" {
			t.Errorf("Stalker's cast: %+v", cast)
		}
		for _, title := range []string{"Mirror", "Nostalghia", "Sacrifice"} {
			if _, err := s.Node(ctx, ids[title], opts); !errors.Is(err, entity.ErrEntityNotFound) {
				t.Errorf("%s: %v, want not found", title, err)
			}
		}
		if byPath, err := s.ByPath(ctx, "/film/Stalker", opts); err != nil || byPath.ID != ids["Stalker"] {
			t.Errorf("by its address: %d %v", byPath.ID, err)
		}

		all, err := s.Nodes(ctx, []int{ids["Solaris"], ids["Mirror"], ids["Stalker"]}, opts)
		if err != nil {
			t.Fatal(err)
		}
		solaris, err := s.Node(ctx, ids["Solaris"], opts)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal([]entity.ContentItem{solaris, stalker})
		if got, _ := json.Marshal(all); string(got) != string(want) {
			t.Errorf("Nodes:\n%s\nwant:\n%s", got, want)
		}
	})
}
