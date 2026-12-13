package entity

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestFieldInstanceDefsSortBySortOrder(t *testing.T) {
	fields := FieldInstanceDefs{
		{ID: 3, SortOrder: 10},
		{ID: 1, SortOrder: 0},
		{ID: 2, SortOrder: 0},
		{ID: 4, SortOrder: 5},
	}

	sorted := fields.SortBySortOrder()

	want := []int{1, 2, 4, 3}
	if len(sorted) != len(want) {
		t.Fatalf("got %d fields, want %d", len(sorted), len(want))
	}
	for i, id := range want {
		if sorted[i].ID != id {
			t.Errorf("position %d: got ID %d, want %d", i, sorted[i].ID, id)
		}
	}

	// Original slice must be untouched.
	if fields[0].ID != 3 {
		t.Errorf("SortBySortOrder mutated the original slice")
	}
}

func TestFieldInstanceDefConfigAccessors(t *testing.T) {
	f := FieldInstanceDef{
		Config: map[string]any{
			"vocabulary_id":       float64(12), // JSON-decoded numbers are float64
			"target_content_type": "events",
			"max_len":             float64(500),
		},
	}
	if got := f.VocabularyID(); got != 12 {
		t.Errorf("VocabularyID() = %d, want 12", got)
	}
	if got := f.TargetContentType(); got != "events" {
		t.Errorf("TargetContentType() = %q, want %q", got, "events")
	}
	if got := f.MaxLen(); got != 500 {
		t.Errorf("MaxLen() = %d, want 500", got)
	}

	empty := FieldInstanceDef{}
	if got := empty.VocabularyID(); got != 0 {
		t.Errorf("VocabularyID() on empty config = %d, want 0", got)
	}
	if got := empty.TargetContentType(); got != "" {
		t.Errorf("TargetContentType() on empty config = %q, want empty", got)
	}
	if got := empty.MaxLen(); got != 255 {
		t.Errorf("MaxLen() on empty config = %d, want default 255", got)
	}
}

func TestApplyFieldFallbacks(t *testing.T) {
	t.Run("empty value with a configured fallback is substituted", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt", FallbackFieldKey: "title"},
			{ID: 2, MachineName: "title"},
		}
		values := map[int]any{1: "", 2: "Foo: Bar"}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "Foo: Bar" {
			t.Fatalf("values[1] = %v, want fallback to apply", values[1])
		}
	})

	t.Run("non-empty value is left untouched even with a configured fallback", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt", FallbackFieldKey: "title"},
			{ID: 2, MachineName: "title"},
		}
		values := map[int]any{1: "Baz: Qux", 2: "Foo: Bar"}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "Baz: Qux" {
			t.Fatalf("values[1] = %v, want unchanged original value", values[1])
		}
	})

	t.Run("no FallbackFieldKey configured is a no-op", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt"},
			{ID: 2, MachineName: "title"},
		}
		values := map[int]any{1: "", 2: "Foo: Bar"}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "" {
			t.Fatalf("values[1] = %v, want still empty (no fallback configured)", values[1])
		}
	})

	t.Run("fallback key with no matching field never panics", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt", FallbackFieldKey: "does_not_exist"},
		}
		values := map[int]any{1: ""}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "" {
			t.Fatalf("values[1] = %v, want still empty (no such field)", values[1])
		}
	})

	t.Run("fallback target that is itself empty leaves the field empty", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt", FallbackFieldKey: "title"},
			{ID: 2, MachineName: "title"},
		}
		values := map[int]any{1: "", 2: ""}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "" {
			t.Fatalf("values[1] = %v, want still empty (fallback target also empty)", values[1])
		}
	})

	t.Run("works for a builtin target key, not just generic machine names", func(t *testing.T) {
		fields := FieldInstanceDefs{
			{ID: 1, MachineName: "title_alt", FallbackFieldKey: string(ViewFieldBuiltinTitle)},
			{ID: 2, MachineName: string(ViewFieldBuiltinTitle)},
		}
		values := map[int]any{1: "  ", 2: "VisionQuest"}
		ApplyFieldFallbacks(fields, values)
		if values[1] != "VisionQuest" {
			t.Fatalf("values[1] = %v, want fallback to the builtin title field", values[1])
		}
	})
}

// TestApplyFieldFallbacksStandIn - another field's value where a field's
// own display takes something else is marked: a text (a title, the names of
// terms) as a FallbackText, what its own field formats (HTML, an address, a
// date) as a FallbackValue of that field, and stays so when a third field
// falls back to it. Where the field shows such values itself it isn't;
// nothing stands in for an image.
func TestApplyFieldFallbacksStandIn(t *testing.T) {
	plain, rich := FieldInstanceDef{FieldType: FieldTypeText}, FieldInstanceDef{FieldType: FieldTypeText, WidgetConfig: map[string]any{"widget": string(WidgetSafeHTML)}}
	of := func(typ ContentTypeFieldType) FieldInstanceDef { return FieldInstanceDef{FieldType: typ} }
	const own, text, value, none = "own", "text", "value", "none"
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	type markup string
	for _, tc := range []struct {
		name  string
		field FieldInstanceDef
		from  FieldInstanceDef
		value any
		want  string
	}{
		{"a text from terms", plain, of(FieldTypeTaxonomy), "Kind A", own},
		{"a text from HTML", plain, rich, "Kind A", value},
		{"a text from an e-mail", plain, of(FieldTypeEmail), "a@example.com", value},
		{"a text from a date", plain, of(FieldTypeDate), day, value},
		{"a text from a module's field", plain, plain, markup("<b>5</b>"), own},
		{"HTML from HTML", rich, rich, "Kind A", own},
		{"HTML from a title", rich, plain, "Kind A", text},
		{"HTML from terms", rich, of(FieldTypeTaxonomy), "Kind A", text},
		{"HTML from a number", rich, of(FieldTypeNumber), 5, value},
		{"HTML from a module's field", rich, plain, markup("<b>5</b>"), value},
		{"an e-mail from a text", of(FieldTypeEmail), plain, "a@example.com", own},
		{"an e-mail from users", of(FieldTypeEmail), of(FieldTypeUser), "Kind A", text},
		{"an e-mail from HTML", of(FieldTypeEmail), rich, "Kind A", value},
		{"a phone from a phone", of(FieldTypePhone), of(FieldTypePhone), "8 800 100", own},
		{"a phone from an e-mail", of(FieldTypePhone), of(FieldTypeEmail), "a@example.com", value},
		{"a phone from content", of(FieldTypePhone), of(FieldTypeReference), "Kind A", text},
		{"a number from a title", of(FieldTypeNumber), plain, "Kind A", text},
		{"a number from a number", of(FieldTypeNumber), of(FieldTypeNumber), 5, own},
		{"a yes or no from a title", of(FieldTypeBool), plain, "Kind A", text},
		{"a yes or no from a number", of(FieldTypeBool), of(FieldTypeNumber), 5, value},
		{"a date from a title", of(FieldTypeDate), plain, "Kind A", text},
		{"a date from a date", of(FieldTypeDate), of(FieldTypeDate), day, own},
		{"an option from terms", of(FieldTypeList), of(FieldTypeTaxonomy), "Kind A", text},
		{"an option from a number", of(FieldTypeList), of(FieldTypeNumber), 5, value},
		{"a link from users", of(FieldTypeLink), of(FieldTypeUser), "Kind A", text},
		{"terms from terms", of(FieldTypeTaxonomy), of(FieldTypeTaxonomy), "Kind A", own},
		{"terms from HTML", of(FieldTypeTaxonomy), rich, "Kind A", value},
		{"users from a title", of(FieldTypeUser), plain, "Kind A", own},
		{"content from a date", of(FieldTypeReference), of(FieldTypeDate), day, value},
		{"an image from a title", of(FieldTypeImage), plain, "Kind A", none},
		{"an image from a date", of(FieldTypeImage), of(FieldTypeDate), day, none},
	} {
		tc.from.ID, tc.from.MachineName = 1, "from"
		tc.field.ID, tc.field.MachineName, tc.field.FallbackFieldKey = 2, "field", "from"
		next := tc.field
		next.ID, next.MachineName, next.FallbackFieldKey = 3, "next", "field"
		values := map[int]any{1: tc.value}
		fields := FieldInstanceDefs{tc.from, tc.field, next}
		ApplyFieldFallbacks(fields, values)
		// A module's fields may be filled after the rest: once more.
		ApplyFieldFallbacks(fields, values)
		var want any
		switch tc.want {
		case own:
			want = tc.value
		case text:
			want = FallbackText("Kind A")
		case value:
			want = FallbackValue{Field: tc.from, Value: tc.value}
		}
		if !reflect.DeepEqual(values[2], want) || !reflect.DeepEqual(values[3], want) {
			t.Errorf("%s: %T %v, then %T %v; want %T %v", tc.name, values[2], values[2], values[3], values[3], want, want)
		}
	}

	// Through an empty field of another type to one of the value's own.
	number, label := of(FieldTypeNumber), plain
	number.ID, number.MachineName = 1, "number"
	label.ID, label.MachineName, label.FallbackFieldKey = 2, "label", "number"
	other := FieldInstanceDef{ID: 3, FieldType: FieldTypeNumber, FallbackFieldKey: "label"}
	values := map[int]any{1: 5}
	ApplyFieldFallbacks(FieldInstanceDefs{number, label, other}, values)
	if values[3] != 5 {
		t.Errorf("a number through a text: %T %v, want 5", values[3], values[3])
	}
	// The creation date in a date's place: by the date's settings, still a
	// moment; those settings themselves aren't touched.
	created := FieldInstanceDef{ID: 1, MachineName: "created_at", FieldType: FieldTypeDate, Config: map[string]any{"timestamp": true, "date_format": "short"}}
	date := FieldInstanceDef{ID: 2, FieldType: FieldTypeDate, FallbackFieldKey: "created_at", Config: map[string]any{"date_format": "medium"}}
	moment := time.Date(2026, 3, 4, 22, 0, 0, 0, time.UTC)
	dates := map[int]any{1: moment}
	ApplyFieldFallbacks(FieldInstanceDefs{created, date}, dates)
	if got, ok := dates[2].(FallbackValue); !ok || got.Value != moment || got.Field.Config["timestamp"] != true || got.Field.Config["date_format"] != "medium" || date.Config["timestamp"] != nil {
		t.Errorf("the creation date in a date's place: %#v, the field's own settings %v", dates[2], date.Config)
	}
	// Printed, a value is what it was.
	if got := fmt.Sprint(values[2]); got != "5" {
		t.Errorf("printed: %q, want 5", got)
	}
}

func TestIsEmptyFieldValue(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want bool
	}{
		{"nil", nil, true},
		{"empty string", "", true},
		{"whitespace-only string", "   ", true},
		{"non-empty string", "x", false},
		{"zero int", 0, true},
		{"non-zero int", 5, false},
		{"zero float64", float64(0), true},
		{"non-zero float64", 1.5, false},
		{"false bool", false, true},
		{"true bool", true, false},
		{"zero time.Time", time.Time{}, true},
		{"non-zero time.Time", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isEmptyFieldValue(tt.v); got != tt.want {
				t.Errorf("isEmptyFieldValue(%#v) = %v, want %v", tt.v, got, tt.want)
			}
		})
	}
}

// TestListItems - a list field's chosen options: their labels and places
// among the options, a value no longer among them as it is (place 0);
// printed - the labels joined.
func TestListItems(t *testing.T) {
	f := FieldInstanceDef{FieldType: FieldTypeList, Config: map[string]any{"allowed_values": []any{
		map[string]any{"value": "great", "label": "✓ Great"}, map[string]any{"value": "miss", "label": "✕ Miss"},
	}}}
	got := f.ListItems([]string{"miss", "great", "gone"})
	want := ListItems{{"miss", "✕ Miss", 2}, {"great", "✓ Great", 1}, {"gone", "gone", 0}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if s := got.String(); s != "✕ Miss, ✓ Great, gone" {
		t.Errorf("printed: %q", s)
	}
	if one := f.ListItems("great"); len(one) != 1 || one[0].Index != 1 {
		t.Errorf("one value: %v", one)
	}
	if len(f.ListItems("")) != 0 || len(f.ListItems(nil)) != 0 {
		t.Error("no value: items")
	}
}
