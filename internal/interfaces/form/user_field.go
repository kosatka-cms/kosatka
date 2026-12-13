package form

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// ParseIDList - the positive IDs of a comma-separated list (a picker's
// hidden input), in order, each once.
func ParseIDList(raw string) []int {
	var ids []int
	seen := map[int]bool{}
	for _, tok := range strings.Split(raw, ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(tok)); err == nil && id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// validateUserIDs - what's wrong with a user field's raw value ("" -
// nothing): not a list of IDs, more users than the field holds. That the
// users exist and have the field's roles - CheckUsers.
func validateUserIDs(ctx context.Context, field entity.FieldInstanceDef, raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	ids := ParseIDList(raw)
	if len(ids) == 0 {
		return i18n.T(ctx, "Illegal value")
	}
	limit := 1
	if field.Multiple() {
		limit = field.MaxValues()
	}
	if limit > 0 && len(ids) > limit {
		return i18n.Plural(ctx, limit, "@field: at most @count person.", "@field: at most @count people.", "@field", field.Label)
	}
	return ""
}

// CheckUsers - what's wrong with the users ids chosen in a user field (""
// - nothing): one who isn't there (users - those who are), or hasn't one
// of the field's roles (UserRoles).
func CheckUsers(ctx context.Context, field entity.FieldInstanceDef, ids []int, users map[int]entity.User) string {
	roles := field.UserRoles()
	for _, id := range ids {
		u, ok := users[id]
		if !ok {
			return i18n.T(ctx, "@field: a chosen user no longer exists.", "@field", field.Label)
		}
		if len(roles) > 0 && !slices.Contains(roles, u.RoleID) {
			return i18n.T(ctx, "@field: @name can't be chosen here.", "@field", field.Label, "@name", u.Username)
		}
	}
	return ""
}
