package form

import (
	"context"
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestUserFieldValue - a user field's hidden input: its IDs in order,
// each once, the rest left out; more users than the field holds, or no
// ID at all, refused.
func TestUserFieldValue(t *testing.T) {
	if got := ParseIDList(" 5, 3,x,5,0,7 "); !slices.Equal(got, []int{5, 3, 7}) {
		t.Errorf("ParseIDList = %v", got)
	}
	ctx := context.Background()
	one := entity.FieldInstanceDef{Label: "Lead", FieldType: entity.FieldTypeUser}
	several := entity.FieldInstanceDef{Label: "Members", FieldType: entity.FieldTypeUser,
		Config: map[string]any{"multiple": true}, WidgetConfig: map[string]any{"max_values": float64(2)}}
	for name, tc := range map[string]struct {
		field entity.FieldInstanceDef
		raw   string
		want  string
	}{
		"empty":        {one, "", ""},
		"one":          {one, "4", ""},
		"two for one":  {one, "4,5", "Lead: at most 1 person."},
		"two":          {several, "4,5", ""},
		"three of two": {several, "4,5,6", "Members: at most 2 people."},
		"not ids":      {several, "x,y", "Illegal value"},
	} {
		if got := validateUserIDs(ctx, tc.field, tc.raw); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// TestCheckUsers - a chosen user who is gone, or without one of the
// field's roles, isn't taken.
func TestCheckUsers(t *testing.T) {
	field := entity.FieldInstanceDef{Label: "Speaker", FieldType: entity.FieldTypeUser, Config: map[string]any{"user_roles": []any{float64(2)}}}
	users := map[int]entity.User{5: {ID: 5, Username: "ivy", RoleID: 2}, 6: {ID: 6, Username: "rose", RoleID: 3}}
	for _, tc := range []struct {
		ids  []int
		want string
	}{
		{nil, ""}, {[]int{5}, ""},
		{[]int{5, 6}, "Speaker: rose can't be chosen here."},
		{[]int{7}, "Speaker: a chosen user no longer exists."},
	} {
		if got := CheckUsers(t.Context(), field, tc.ids, users); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.ids, got, tc.want)
		}
	}
}
