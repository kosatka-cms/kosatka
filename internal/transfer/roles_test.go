package transfer

import (
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
)

// TestRoleWarnings - what people get and lose with a role is told.
func TestRoleWarnings(t *testing.T) {
	for _, c := range []struct {
		name    string
		was, v  *Role
		want    string
		silence bool
	}{
		{name: "nothing new", was: &Role{Name: "cook", Permissions: []string{"a"}}, v: &Role{Name: "cook", Label: "Cook", Permissions: []string{"a", "b"}}, silence: true},
		{name: "its own permissions", v: &Role{Name: "cook", Permissions: []string{service.PermAdministerPermissions}}, want: "give itself any permission"},
		{name: "everyone", was: &Role{Name: entity.RoleUser}, v: &Role{Name: entity.RoleUser, Permissions: []string{"a"}}, want: "every signed-in account"},
		{name: "full access", was: &Role{Name: "cook"}, v: &Role{Name: "cook", FullAccess: true}, want: "gets full access"},
		{name: "no more full access", was: &Role{Name: "cook", FullAccess: true}, v: &Role{Name: "cook"}, want: "loses full access"},
		{name: "less", was: &Role{Name: "cook", Permissions: []string{"a", "b", "c"}}, v: &Role{Name: "cook", Permissions: []string{"b"}}, want: "who have it: 2"},
	} {
		got := strings.Join(roleWarnings(c.was, c.v), "\n")
		if (got == "") != c.silence || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNormalizeRoles - a role without a label is named by its name, with
// full access it has no permissions of its own.
func TestNormalizeRoles(t *testing.T) {
	f := &File{Roles: []Role{{Name: " cook ", Permissions: []string{"b", "a", "b"}}, {Name: "head", Label: "Head", FullAccess: true, Permissions: []string{"a"}}}}
	f.normalizeRoles()
	if r := f.Roles[0]; r.Name != "cook" || r.Label != "cook" || strings.Join(r.Permissions, " ") != "a b" {
		t.Errorf("%+v", r)
	}
	if r := f.Roles[1]; r.Permissions != nil {
		t.Errorf("%+v", r)
	}
}
