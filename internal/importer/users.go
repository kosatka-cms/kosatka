package importer

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/role"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/user"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// FindUser - the account with p's email (0 - none, or no email).
func (imp *Import) FindUser(ctx context.Context, p Person) (int, error) {
	email := entity.NormalizeEmail(p.Email)
	if email == "" {
		return 0, nil
	}
	id, err := imp.client(ctx).User.Query().Where(user.Email(email)).OnlyID(ctx)
	if generated.IsNotFound(err) {
		return 0, nil
	}
	return id, err
}

// CreateUser adds p's account: a member's, its password unknown to
// anyone (they set one by resetting it), its email taken as verified.
func (imp *Import) CreateUser(ctx context.Context, p Person) (int, error) {
	if err := imp.write(); err != nil {
		return 0, err
	}
	c := imp.client(ctx)
	if imp.memberRole == 0 {
		id, err := c.Role.Query().Where(role.Name(entity.RoleUser)).OnlyID(ctx)
		if err != nil {
			return 0, fmt.Errorf("the %s role: %w", entity.RoleUser, err)
		}
		imp.memberRole = id
	}
	name, err := freeName(ctx, c, truncate(strings.TrimSpace(p.Name), 60), truncate(strings.TrimSpace(p.Login), 60))
	if err != nil {
		return 0, err
	}
	alias := slug.Generate(p.Login)
	if alias == "" {
		alias = slug.Generate(name)
	}
	if alias == "" {
		alias = "author"
	}
	userSlug := entity.UserSlugFromAlias(alias)
	for i := 2; ; i++ {
		taken, err := c.User.Query().Where(user.Slug(userSlug)).Exist(ctx)
		if err != nil {
			return 0, err
		}
		if !taken {
			break
		}
		userSlug = entity.UserSlugFromAlias(fmt.Sprintf("%s-%d", alias, i))
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return 0, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(base64.RawURLEncoding.EncodeToString(secret)), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	q := c.User.Create().
		SetUsername(name).SetSlug(userSlug).SetPasswordHash(string(hash)).
		SetStatus(1).SetRoleID(imp.memberRole).
		SetCreatedAt(imp.now).SetUpdatedAt(imp.now)
	if email := entity.NormalizeEmail(p.Email); email != "" {
		q = q.SetEmail(email).SetEmailVerified(true)
	}
	u, err := q.Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("the account %q: %w", name, err)
	}
	return u.ID, nil
}

// freeName - the first of names no account has, else the first with
// "-2", "-3"…
func freeName(ctx context.Context, c *generated.Client, names ...string) (string, error) {
	var candidates []string
	for _, n := range names {
		if n != "" {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) == 0 {
		candidates = []string{"author"}
	}
	for i := 1; ; i++ {
		for _, n := range candidates {
			if i > 1 {
				n = fmt.Sprintf("%s-%d", n, i)
			}
			taken, err := c.User.Query().Where(user.Username(n)).Exist(ctx)
			if err != nil {
				return "", err
			}
			if !taken {
				return n, nil
			}
		}
	}
}
