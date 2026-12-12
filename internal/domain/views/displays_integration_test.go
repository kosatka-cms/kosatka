//go:build dbintegration

package views_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"entgo.io/ent/dialect"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/viewquery"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// eachService runs run with the Views of a new core database on every test
// server; the second argument is an account's ID.
func eachService(t *testing.T, run func(t *testing.T, s views.Service, user int)) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		if db.Driver == "pgx" {
			database.SetDialect(dialect.Postgres)
			t.Cleanup(func() { database.SetDialect(dialect.MySQL) })
		}
		ctx := context.Background()
		if _, err := (migrations.Runner{DB: db.DB, Dialect: db.Dialect}).Install(ctx, migrations.CoreSet); err != nil {
			t.Fatal(err)
		}
		client := database.ClientFor(db.DB)
		role, err := client.Role.Query().First(ctx)
		if err != nil {
			t.Fatal(err)
		}
		u, err := client.User.Create().SetUsername("ada").SetSlug("ada").SetEmail("ada@example.com").SetPasswordHash("-").SetRoleID(role.ID).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		run(t, views.NewService(database.NewViewRepository(client), viewquery.New(client), database.NewContentTypeRepository(client),
			database.NewUnitOfWork(client), nil, slog.New(slog.DiscardHandler)), u.ID)
	})
}

// rows - what the display's own rows are by, in their order.
func rows(t *testing.T, s views.Service, displayID int) (filters, sorts, fields []string) {
	t.Helper()
	ctx := context.Background()
	a, errA := s.FiltersByViewID(ctx, displayID)
	b, errB := s.SortsByViewID(ctx, displayID)
	c, errC := s.FieldsByViewID(ctx, displayID)
	if err := errors.Join(errA, errB, errC); err != nil {
		t.Fatal(err)
	}
	for _, x := range a.SortBySortOrder() {
		filters = append(filters, string(x.BuiltinField))
	}
	for _, x := range b.SortBySortOrder() {
		sorts = append(sorts, string(x.BuiltinField))
	}
	for _, x := range c.SortBySortOrder() {
		fields = append(fields, string(x.BuiltinField))
	}
	return filters, sorts, fields
}

// TestCloneDisplay - a display cloned for the first time gets a View: its
// Default has the display's settings and rows, the display keeps its own,
// and the copy has them too.
func TestCloneDisplay(t *testing.T) {
	eachService(t, func(t *testing.T, s views.Service, user int) {
		ctx := context.Background()
		d, err := s.CreateView(ctx, entity.ViewDisplayDef{Label: "News", BaseEntity: entity.ViewBaseEntityContent, DisplayType: entity.ViewDisplayTypePage,
			URLPath: "news", DisplayStyle: entity.ViewDisplayStyleGrid, GridColumns: 4, PageSize: 7, Status: 1, CreatedBy: user})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetRows(ctx, d.ID, entity.ViewFilterDefs{{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"}},
			entity.ViewSortDefs{{BuiltinField: entity.ViewSortBuiltinCreatedAt, Direction: "desc"}}, entity.ViewFieldDefs{{BuiltinField: entity.ViewFieldBuiltinTitle}}); err != nil {
			t.Fatal(err)
		}
		copied, err := s.CloneDisplay(ctx, d.ID, user)
		if err != nil {
			t.Fatal(err)
		}
		source, err := s.ViewByID(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if source.ViewID == nil || copied.ViewID == nil || *source.ViewID != *copied.ViewID || copied.Status != 0 || copied.URLPath == source.URLPath {
			t.Fatalf("the display %+v, its copy %+v", source, copied)
		}
		group, err := s.ViewContainerByID(ctx, *source.ViewID)
		if err != nil || group.Label != "News" {
			t.Errorf("the View %+v, %v", group, err)
		}
		list, err := s.Views(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(v entity.ViewDisplayDef) bool { return v.IsDefault })
		if i < 0 {
			t.Fatal("no Default display")
		}
		def := list[i]
		if def.Label != "News - Default" || views.GroupLabel(def.Label) != "News" || def.Status != 0 || def.CreatedBy != user {
			t.Errorf("the Default display %+v", def)
		}
		for what, x := range map[string]entity.ViewDisplayDef{"the Default": def, "the display": *source, "the copy": *copied} {
			if x.PageSize != 7 || x.GridColumns != 4 || x.DisplayStyle != entity.ViewDisplayStyleGrid {
				t.Errorf("%s: settings %+v", what, x)
			}
			filters, sorts, fields := rows(t, s, x.ID)
			if !slices.Equal(filters, []string{"status"}) || !slices.Equal(sorts, []string{"created_at"}) || !slices.Equal(fields, []string{"title"}) {
				t.Errorf("%s: rows %q %q %q", what, filters, sorts, fields)
			}
		}
		// The next copy joins the View.
		if again, err := s.CloneDisplay(ctx, copied.ID, user); err != nil || *again.ViewID != *source.ViewID {
			t.Errorf("a copy of the copy: %+v, %v", again, err)
		}
	})
}

// TestSetRows - the rows given replace the display's, in their order; one
// of them wrong changes nothing; a module's that is off is kept as it is.
func TestSetRows(t *testing.T) {
	eachService(t, func(t *testing.T, s views.Service, user int) {
		ctx := context.Background()
		d, err := s.CreateView(ctx, entity.ViewDisplayDef{Label: "News", BaseEntity: entity.ViewBaseEntityContent, DisplayType: entity.ViewDisplayTypeBlock,
			DisplayStyle: entity.ViewDisplayStyleList, GridColumns: 1, PageSize: 10, CreatedBy: user})
		if err != nil {
			t.Fatal(err)
		}
		sorts := entity.ViewSortDefs{{BuiltinField: "ratings.score", Direction: "desc", Params: map[string]string{"votes": "5"}}, {BuiltinField: entity.ViewSortBuiltinTitle, Direction: "asc"}}
		fields := entity.ViewFieldDefs{{BuiltinField: entity.ViewFieldBuiltinTitle}, {BuiltinField: entity.ViewFieldBuiltinAuthor}, {BuiltinField: "ratings.stars"}}
		if err := s.SetRows(ctx, d.ID, entity.ViewFilterDefs{{BuiltinField: entity.ViewFilterBuiltinPromote, Operator: entity.ViewFilterOperatorEq, Value: "1"}}, sorts, fields); err != nil {
			t.Fatal(err)
		}
		slices.Reverse(fields)
		if err := s.SetRows(ctx, d.ID, nil, sorts, fields); err != nil {
			t.Fatal(err)
		}
		check := func(when string) {
			t.Helper()
			a, b, c := rows(t, s, d.ID)
			if len(a) != 0 || !slices.Equal(b, []string{"ratings.score", "title"}) || !slices.Equal(c, []string{"ratings.stars", "author", "title"}) {
				t.Errorf("%s: %q %q %q", when, a, b, c)
			}
		}
		check("replaced")
		if kept, err := s.SortsByViewID(ctx, d.ID); err != nil || kept.SortBySortOrder()[0].Params["votes"] != "5" || kept.SortBySortOrder()[1].SortOrder != 10 {
			t.Errorf("the sorts %+v, %v", kept, err)
		}
		err = s.SetRows(ctx, d.ID, entity.ViewFilterDefs{{BuiltinField: entity.ViewFilterBuiltinStatus, Operator: "like", Value: "1"}}, nil, nil)
		if !errors.Is(err, views.ErrFilterOperatorUnsupported) {
			t.Errorf("a wrong filter: %v", err)
		}
		check("a wrong filter")
	})
}
