//go:build dbintegration

package database_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"github.com/gorilla/sessions"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// The taxonomy and a menu as data on the store: a vocabulary's terms in
// its tree's order with their depths, a term's depth; a guest's menu
// without the links to a draft, to an item for editors only (and the
// link under it), to one in the trash, nor the disabled link; the link
// to a published item and the address elsewhere kept.
func TestContentRepresentationNavStore(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		seedUser(t, db)
		client := entClient(db)
		repo, factory, fields, roleFields := filmsFixture(ctx, t, client)
		ids := films(ctx, t, db, repo, fields, roleFields)
		nodes := database.NewNodeRepository(client)
		taxonomy := database.NewTaxonomyRepository(client)
		menus := database.NewMenuRepository(client)

		genres, err := taxonomy.CreateVocabulary(ctx, "Genres", "genres", "genres", "", true, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		term := func(name string, weight, parent int) int {
			t.Helper()
			created, err := taxonomy.CreateTermFull(ctx, genres.ID, name, "genres/"+name, "", weight, parent, 1)
			if err != nil {
				t.Fatal(err)
			}
			return created.ID
		}
		scifi := term("scifi", 1, 0)
		drama := term("drama", 0, 0)
		space := term("space", 0, scifi)
		term("cyberpunk", 1, scifi)
		term("opera", 0, space)

		main, err := menus.CreateMenu(ctx, entity.MenuDef{MachineName: "main", Label: "Main"})
		if err != nil {
			t.Fatal(err)
		}
		link := func(title string, linkType entity.MenuLinkType, nodeID int, url string, weight int, enabled bool, parent *int) int {
			t.Helper()
			l := entity.MenuLinkDef{MenuID: main.ID, Title: title, LinkType: linkType, LinkURL: url, Weight: weight, Enabled: enabled, ParentID: parent}
			if nodeID > 0 {
				l.LinkNodeID = &nodeID
			}
			created, err := menus.CreateMenuLink(ctx, l)
			if err != nil {
				t.Fatal(err)
			}
			return created.ID
		}
		link("Stalker", entity.MenuLinkNode, ids["Stalker"], "", 0, true, nil)
		nostalghia := link("Nostalghia", entity.MenuLinkNode, ids["Nostalghia"], "", 1, true, nil)
		link("Under Nostalghia", entity.MenuLinkURL, 0, "/about", 0, true, &nostalghia)
		link("Mirror", entity.MenuLinkNode, ids["Mirror"], "", 2, true, nil)
		link("Sacrifice", entity.MenuLinkNode, ids["Sacrifice"], "", 3, true, nil)
		link("Old", entity.MenuLinkURL, 0, "/old", 4, false, nil)
		link("Code", entity.MenuLinkURL, 0, "https://code.example.org", 5, true, nil)

		s := service.NewContentRepresentation(service.ContentRepresentationDeps{
			Auth:         service.NewAuthService(nil, sessions.CookieStore{}, nil),
			ContentTypes: database.NewContentTypeRepository(client),
			Dynamic:      factory,
			Nodes:        nodes,
			Refs: service.FieldRefSources{Files: database.NewFileRepository(client.File), Terms: taxonomy,
				Users: database.NewUserRepository(client.User, database.NewUserFieldRepository(db.DB)), Nodes: nodes},
			TextFormats: database.NewTextFormatRepository(client),
			ImageStyles: database.NewImageStyleRepository(client),
			Taxonomy:    service.NewTaxonomyService(taxonomy, slog.Default()),
			Menus: service.NewMenuService(menus, nodes, taxonomy, database.NewViewRepository(client),
				database.NewUnitOfWork(client), slog.Default()),
		})
		opts := service.RepresentOptions{BaseURL: "https://example.com"}

		terms, err := s.Terms(ctx, genres.ID, opts)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for _, tm := range terms {
			order = append(order, tm.Name+":"+string(rune('0'+tm.Depth)))
		}
		if want := []string{"drama:0", "scifi:0", "space:1", "opera:2", "cyberpunk:1"}; !slices.Equal(order, want) {
			t.Errorf("the tree's order: %v, want %v", order, want)
		}
		if terms[2].URL == nil || *terms[2].URL != "https://example.com/genres/space" || terms[2].Parent == nil || *terms[2].Parent != scifi {
			t.Errorf("space: %+v", terms[2])
		}
		if opera, err := s.Term(ctx, terms[3].ID, opts); err != nil || opera.Depth != 2 || opera.Vocabulary != genres.ID {
			t.Errorf("opera: %+v %v", opera, err)
		}
		if d, err := s.Term(ctx, drama, opts); err != nil || d.Depth != 0 || d.Parent != nil {
			t.Errorf("drama: %+v %v", d, err)
		}

		menu, err := s.Menu(ctx, "main", opts)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, l := range menu.Items {
			titles = append(titles, l.Title)
		}
		if !slices.Equal(titles, []string{"Stalker", "Code"}) {
			t.Errorf("a guest's menu: %v, want Stalker, Code", titles)
		}
		if l := menu.Items[0]; l.URL == nil || *l.URL != "https://example.com/film/Stalker" || l.Target.Type != entity.MenuTargetContent || *l.Target.ID != ids["Stalker"] {
			t.Errorf("Stalker's link: %+v", l)
		}
		if l := menu.Items[1]; l.URL == nil || *l.URL != "https://code.example.org" || l.Path != nil || l.Target.ID != nil {
			t.Errorf("the address elsewhere: %+v", l)
		}
	})
}
