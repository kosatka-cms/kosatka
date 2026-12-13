package form

import (
	"reflect"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestFieldTypesValued - every field type is decided for the form's
// values (fieldValues); only a group has none.
func TestFieldTypesValued(t *testing.T) {
	for _, ft := range entity.FieldTypes {
		value, ok := fieldValues[ft]
		if !ok {
			t.Errorf("%s: not in fieldValues - decide its value from the form", ft)
		}
		if (value == nil) != (ft == entity.FieldTypeGroup) {
			t.Errorf("%s: has a value: %v", ft, value != nil)
		}
	}
}

// TestValues - the form's raw values typed: an empty one is none (a
// checkbox - no), a malformed one too; one or several by the field.
func TestValues(t *testing.T) {
	multiple := map[string]any{"multiple": true}
	for _, tc := range []struct {
		field entity.FieldInstanceDef
		raw   string
		want  any
	}{
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeEmail}, " info@example.com ", "info@example.com"},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypePhone}, " ", nil},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeNumber}, "2.5", 2.5},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeNumber}, "two", nil},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeBool}, "1", true},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeBool}, "", false},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeDate}, "2027-01-17", time.Date(2027, 1, 17, 0, 0, 0, 0, time.UTC)},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeDate}, "17.01.2027", nil},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeReference}, "5", 5},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeReference}, "0", nil},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeTaxonomy, Config: multiple}, "5, 7", []int{5, 7}},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeUser}, "3", []int{3}},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeList}, "red", "red"},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeList, Config: multiple}, "red, blue", []string{"red", "blue"}},
	} {
		tc.field.ID = 1
		values, _ := (&DynamicForm{FieldValues: map[int]string{1: tc.raw}}).Values(entity.FieldInstanceDefs{tc.field})
		if got := values[1]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %q (several %v): %#v, want %#v", tc.field.FieldType, tc.raw, tc.field.Multiple(), got, tc.want)
		}
	}
}

// TestTextValueSanitized - a text's HTML is sanitized whatever its field:
// a text format's, or the legacy widgets' (safe_html, wysiwyg); a plain
// text is kept as typed (it is escaped on output).
func TestTextValueSanitized(t *testing.T) {
	raw := `<p>Hi</p><script>alert(1)</script>`
	for _, tc := range []struct {
		widget entity.FieldWidget
		want   string
	}{
		{entity.WidgetWYSIWYG, `<p>Hi</p>`},
		{entity.WidgetSafeHTML, `<p>Hi</p>`},
		{entity.WidgetTextarea, raw},
	} {
		field := entity.FieldInstanceDef{ID: 1, FieldType: entity.FieldTypeText, WidgetConfig: map[string]any{"widget": string(tc.widget)}}
		got, _, ok := textValue(&DynamicForm{FieldValues: map[int]string{1: raw}}, field)
		if !ok || got != tc.want {
			t.Errorf("%s: %q, want %q", tc.widget, got, tc.want)
		}
	}
}
