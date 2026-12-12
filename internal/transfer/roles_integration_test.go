//go:build dbintegration

package transfer

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// grant gives the role the permissions besides those it has.
func (s *testSite) grant(role string, permissions ...string) {
	s.t.Helper()
	ctx := context.Background()
	r, err := s.roles.ByName(ctx, role)
	if err != nil {
		s.t.Fatal(err)
	}
	if r.Permissions == nil {
		r.Permissions = map[string]any{}
	}
	for _, p := range permissions {
		r.Permissions[p] = true
	}
	if _, err := s.roles.Update(ctx, *r); err != nil {
		s.t.Fatal(err)
	}
}

// granted - the permissions the role holds, as the database has them.
func (s *testSite) granted(role string) []string {
	s.t.Helper()
	r, err := s.roles.ByName(context.Background(), role)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for p := range r.Permissions {
		if r.Grants(p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// TestTransferRoles - the roles come only when they are named; a role gets
// what it has in the file and loses what it hasn't, of the permissions the
// file's site knows: those of what is only here stay.
func TestTransferRoles(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db, "moderator")
		s.apply(&File{ContentTypes: []ContentType{{Name: "own_type", Label: "Own", Publishing: entity.NodePublished, Comments: entity.CommentModeOpen}}})
		s.grant("moderator", "create own_type content", "administer content", "access administration pages", "moderate content", "no such permission")
		before := s.granted("moderator")
		file := fixture(t)

		// Not named, the roles stay apart.
		p, err := s.Compare(ctx, file, Options{User: s.opts.User})
		if err != nil {
			t.Fatal(err)
		}
		if !p.RolesLeft || p.Count(func(c Change) bool { return c.Kind == KindRole }) != 0 {
			t.Errorf("the roles are compared unasked: %v, %+v", p.RolesLeft, p.Changes)
		}
		// Alone, without the types they are for: these permissions wait.
		if p, err = s.Compare(ctx, file, Options{User: s.opts.User, Sections: []string{SectionRoles}}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"create dish content", "edit own dish content", "use_text_format_recipe_html"}; !slices.Equal(p.MissingPermissions, want) || p.RolesLeft {
			t.Errorf("the permissions of what isn't here: %q, want %q", p.MissingPermissions, want)
		}
		if got := s.granted("moderator"); !slices.Equal(got, before) {
			t.Errorf("a comparison changed the role: %q", got)
		}

		p = s.apply(file)
		c := change(t, p, KindRole, "moderator")
		if want := []Difference{
			{"label", `"moderator"`, `"Moderators"`},
			{"permissions.access administration pages", "true", "false"},
			{"permissions.create dish content", "false", "true"},
			{"permissions.edit own dish content", "false", "true"},
			{"permissions.use_text_format_recipe_html", "false", "true"},
		}; !slices.Equal(c.Differences, want) {
			t.Errorf("the role differs in %+v, want %+v", c.Differences, want)
		}
		if !strings.Contains(c.Warnings.String(), "taken away from those who have it: 1") {
			t.Errorf("the warnings of the role: %q", c.Warnings)
		}
		if gets, loses := []string{"create dish content", "edit own dish content", "use_text_format_recipe_html"}, []string{"access administration pages"}; !slices.Equal(c.Gets, gets) || !slices.Equal(c.Loses, loses) {
			t.Errorf("the role gets %q and loses %q, want %q and %q", c.Gets, c.Loses, gets, loses)
		}
		if c := change(t, p, KindRole, "club_head"); c.Status != Added || !strings.Contains(c.Warnings.String(), "gets full access") {
			t.Errorf("a new role with full access: %+v", c)
		}
		if c := change(t, p, KindRole, "user"); c.Status != OnlyHere {
			t.Errorf("a role the file hasn't: %+v", c)
		}
		want := []string{"administer content", "create dish content", "create own_type content", "edit own dish content", "moderate content", "no such permission", "use_text_format_recipe_html"}
		if got := s.granted("moderator"); !slices.Equal(got, want) {
			t.Errorf("the role has %q, want %q", got, want)
		}
		if got := s.granted("club_head"); !slices.Equal(got, []string{entity.PermFullAccess}) {
			t.Errorf("the role with full access has %q", got)
		}
		if again := s.compare(file); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}
	})
}

// TestTransferRolesRefused - the roles that can't be as in the file: the
// last one to have full access among them. A content type that can't be
// applied takes its permissions with it.
func TestTransferRolesRefused(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		f := &File{
			Sections:     []string{SectionRoles, SectionContentTypes},
			ContentTypes: []ContentType{{Name: "dish", Label: "Dish", Publishing: "some day", Comments: entity.CommentModeOpen}},
			Permissions:  []string{"create dish content", "moderate content"},
			Roles: []Role{
				{Name: entity.RoleAdmin, Label: "Administrator", Permissions: []string{"moderate content"}},
				{Name: entity.RoleUser, Label: "Everyone", FullAccess: true},
				{Name: entity.RoleAnonymous, Label: "Guest"},
				{Name: "Head cook", Label: "Head cook"},
				{Name: "cook", Label: "Cook", Permissions: []string{"create dish content", "moderate content"}},
			},
		}
		p := s.compare(f)
		for _, w := range []struct{ name, want string }{
			{entity.RoleAdmin, "no account of the site would have it"},
			{entity.RoleUser, "every signed-in account has this role"},
			{entity.RoleAnonymous, "they have no permissions"},
			{"Head cook", "the name: "},
		} {
			if c := change(t, p, KindRole, w.name); c.Applied() || !strings.Contains(c.Problems.String(), w.want) {
				t.Errorf("%s: the problems %q, want %q", w.name, c.Problems, w.want)
			}
		}
		if _, err := s.Apply(context.Background(), f, s.opts); err != nil {
			t.Fatal(err)
		}
		if got := s.granted("cook"); !slices.Equal(got, []string{"moderate content"}) || !slices.Equal(p.MissingPermissions, []string{"create dish content"}) {
			t.Errorf("the cook has %q, passed over %q", got, p.MissingPermissions)
		}
		if got := s.granted(entity.RoleAdmin); !slices.Equal(got, []string{entity.PermFullAccess}) {
			t.Errorf("the administrators have %q", got)
		}

		// Another account has full access: this role may lose it.
		s.grant("cook", entity.PermFullAccess)
		cook, err := s.roles.ByName(context.Background(), "cook")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.client.User.UpdateOneID(s.opts.User).SetRoleID(cook.ID).Exec(context.Background()); err != nil {
			t.Fatal(err)
		}
		f.Roles, f.ContentTypes = f.Roles[:1], nil
		if c := change(t, s.apply(f), KindRole, entity.RoleAdmin); !c.Applied() || !strings.Contains(c.Warnings.String(), "loses full access") {
			t.Errorf("the role that loses full access: %+v", c)
		}
		if got := s.granted(entity.RoleAdmin); !slices.Equal(got, []string{"moderate content"}) {
			t.Errorf("the administrators have %q, want what the file has", got)
		}
	})
}

// TestTransferRoleWithTheType - a role the file brings is there for what
// refers to it: who may view a type's content, whom a field lists.
func TestTransferRoleWithTheType(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		file := fixture(t)
		p, err := s.Compare(context.Background(), file, Options{User: s.opts.User})
		if err != nil {
			t.Fatal(err)
		}
		if c := change(t, p, KindField, "club_cook"); !strings.Contains(c.Problems.String(), `no role "moderator" here (the file has it: take its roles too)`) {
			t.Errorf("the field of a role that isn't here: %q", c.Problems)
		}
		if c := change(t, p, KindContentType, "dish"); !strings.Contains(c.Warnings.String(), `no role "moderator" here`) {
			t.Errorf("the type viewed by a role that isn't here: %q", c.Warnings)
		}
		if c := change(t, s.apply(file), KindContentType, "dish"); strings.Contains(c.Warnings.String(), "no role") {
			t.Errorf("the role comes with the file: %q", c.Warnings)
		}
	})
}
