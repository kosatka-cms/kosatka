package transfer

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Role - a role (entity.Role; Label - its Description) and what it may do:
// everything (FullAccess), or Permissions, sorted - those granted.
//
// A role's permissions are told only among those the file's site has
// (File.Permissions): one it doesn't have - of a content type only here, of
// a module it hasn't - stays here as it is.
type Role struct {
	Name        string   `yaml:"name"`
	Label       string   `yaml:"label"`
	FullAccess  bool     `yaml:"full_access,omitempty"`
	Permissions []string `yaml:"permissions,omitempty"`
}

// roleName - the name a new role may take (service.ErrRoleName).
var roleName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,49}$`)

// normalizeRoles - File.normalize of the roles: one without a label has its
// name for it, one with full access no permissions of its own.
func (f *File) normalizeRoles() {
	for i := range f.Roles {
		r := &f.Roles[i]
		trim(&r.Name, &r.Label)
		if r.Label == "" {
			r.Label = r.Name
		}
		if r.FullAccess {
			r.Permissions = nil
		}
		slices.Sort(r.Permissions)
		r.Permissions = slices.Compact(r.Permissions)
	}
	slices.Sort(f.Permissions)
}

// readRoles reads the roles, with the permissions the site has.
func (s *Site) readRoles(ctx context.Context, h *snapshot) error {
	groups, err := s.permissions.Catalog(ctx)
	if err != nil {
		return err
	}
	for _, g := range groups {
		for _, p := range g.Permissions {
			h.file.Permissions = append(h.file.Permissions, p.Key)
		}
	}
	list, err := s.permissions.Roles(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.roles[d.Name] = d
		r := Role{Name: d.Name, Label: d.Label(), FullAccess: d.Grants(entity.PermFullAccess)}
		for _, p := range h.file.Permissions {
			if d.Grants(p) {
				r.Permissions = append(r.Permissions, p)
			}
		}
		h.file.Roles = append(h.file.Roles, r)
	}
	slices.SortFunc(h.file.Roles, func(a, b Role) int { return strings.Compare(a.Name, b.Name) })
	h.file.normalizeRoles()
	return nil
}

// fitRoles leaves the file's roles the permissions there are here once the
// file is applied - there tells which of its content types and text formats
// will be - and gives them those they have here and the file's site doesn't
// know of.
func (c *comparison) fitRoles(there func(k Kind, name string) bool) {
	known := map[string]bool{}
	for _, p := range c.here.file.Permissions {
		known[p] = true
	}
	for _, e := range c.entries {
		if !there(e.kind, e.name) {
			continue
		}
		switch v := e.value.(type) {
		case *ContentType:
			if !v.FieldSet {
				for _, p := range service.NodeTypePermissions(v.Name) {
					known[p] = true
				}
			}
		case *TextFormat:
			known[service.PermUseTextFormat(v.Name)] = true
		}
	}
	for i := range c.file.Roles {
		r := &c.file.Roles[i]
		var kept []string
		for _, p := range r.Permissions {
			if known[p] {
				kept = append(kept, p)
			} else if !slices.Contains(c.missingPermissions, p) {
				c.missingPermissions = append(c.missingPermissions, p)
			}
		}
		for _, h := range c.here.file.Roles {
			if h.Name != r.Name {
				continue
			}
			for _, p := range h.Permissions {
				// With full access here they mean nothing: they stay too.
				if !slices.Contains(kept, p) && (r.FullAccess || !slices.Contains(c.file.Permissions, p)) {
					kept = append(kept, p)
				}
			}
		}
		slices.Sort(kept)
		r.Permissions = kept
	}
}

// noRole - that there is no role named name, and that the file has it when
// it does.
func (c *comparison) noRole(name string) error {
	if _, ok := c.all[entryKey{KindRole, name}]; ok {
		return i18n.Errorf("no role \"@name\" here (the file has it: take its roles too)", "@name", name)
	}
	return i18n.Errorf("no role \"@name\" here", "@name", name)
}

func (c *comparison) checkRole(ctx context.Context, p *Messages, v *Role, isNew bool) error {
	if isNew && !roleName.MatchString(v.Name) {
		p.add(errMachineName)
	}
	if v.Name == entity.RoleAnonymous {
		p.add(i18n.Errorf("\"@name\" are the guests: they have no permissions", "@name", v.Name))
	}
	here := c.here.roles[v.Name]
	if v.FullAccess && v.Name == entity.RoleUser {
		p.add(i18n.Errorf("every signed-in account has this role: it can't have full access"))
	}
	if here.Grants(entity.PermFullAccess) && !v.FullAccess {
		left, err := c.administratorsLeft(ctx)
		if err != nil {
			return err
		}
		if !left {
			p.add(i18n.Errorf("it has full access here: without it no account of the site would have it"))
		}
	}
	return nil
}

// administratorsLeft - an account with full access is there once the file
// is applied.
func (c *comparison) administratorsLeft(ctx context.Context) (bool, error) {
	for _, name := range sortedKeys(c.here.roles) {
		r := c.here.roles[name]
		full := r.Grants(entity.PermFullAccess)
		if c.brought(KindRole, name) {
			full = c.in[entryKey{KindRole, name}].value.(*Role).FullAccess
		}
		if !full {
			continue
		}
		if n, err := c.site.roles.CountUsers(ctx, r.ID); err != nil || n > 0 {
			return n > 0, err
		}
	}
	return false, nil
}

// roleWarnings - what to know before saving the role v over was (nil -
// none): what those who have it may do more and less.
func roleWarnings(was, v *Role) Messages {
	var out Messages
	add := out.add
	if was == nil {
		was = &Role{}
	}
	if v.FullAccess != was.FullAccess {
		if v.FullAccess {
			add(i18n.Errorf("it gets full access: who has the role may do everything"))
		} else {
			add(i18n.Errorf("it loses full access: who has the role may do only what is listed"))
		}
	}
	more := missing(v.Permissions, was.Permissions)
	if slices.Contains(more, service.PermAdministerPermissions) {
		add(i18n.Errorf("\"@name\" lets the role give itself any permission", "@name", service.PermAdministerPermissions))
	}
	if v.Name == entity.RoleUser && len(more) > 0 {
		add(i18n.Errorf("every signed-in account gets what it gets"))
	}
	if less := missing(was.Permissions, v.Permissions); len(less) > 0 {
		add(i18n.Errorf("permissions are taken away from those who have it: @count", "@count", len(less)))
	}
	return out
}

// missing - those of list that other hasn't.
func missing(list, other []string) []string {
	var out []string
	for _, s := range list {
		if !slices.Contains(other, s) {
			out = append(out, s)
		}
	}
	return out
}

// createRole creates a new role, without permissions: the content types it
// is for may come after it (saveRole).
func (w *writer) createRole(ctx context.Context, e entry) error {
	v := e.value.(*Role)
	if w.here.has(KindRole, v.Name) {
		return nil
	}
	created, err := w.site.permissions.CreateRole(ctx, v.Name, v.Label)
	if err == nil {
		w.here.roles[v.Name] = *created
	}
	return err
}

func (w *writer) saveRole(ctx context.Context, e entry) error {
	v := e.value.(*Role)
	r := w.here.roles[v.Name]
	if r.Label() != v.Label {
		if err := w.site.permissions.RenameRole(ctx, r.ID, v.Label); err != nil {
			return err
		}
	}
	// No page of the admin changes full access, so no service does.
	if r.Grants(entity.PermFullAccess) != v.FullAccess {
		role, err := w.site.roles.ByID(ctx, r.ID)
		if err != nil {
			return err
		}
		granted := maps.Clone(role.Permissions)
		if granted == nil {
			granted = map[string]any{}
		}
		delete(granted, entity.PermFullAccess)
		if v.FullAccess {
			granted[entity.PermFullAccess] = true
		}
		role.Permissions, role.UpdatedAt = granted, time.Now()
		if _, err := w.site.roles.Update(ctx, *role); err != nil {
			return err
		}
	}
	granted := map[string]bool{}
	for _, p := range v.Permissions {
		granted[p] = true
	}
	return w.site.permissions.SaveGrants(ctx, r.ID, granted)
}
