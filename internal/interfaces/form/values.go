package form

import (
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// fieldValue - a field's value from the resolved form f (false - none) and,
// a text, its text format.
type fieldValue func(f *DynamicForm, field entity.FieldInstanceDef) (v any, textFormat int, ok bool)

// fieldValues - the value of each field type; a group has none. Every
// field type is here (TestFieldTypesValued).
var fieldValues = map[entity.ContentTypeFieldType]fieldValue{
	entity.FieldTypeText:   textValue,
	entity.FieldTypeEmail:  trimmedValue,
	entity.FieldTypePhone:  trimmedValue,
	entity.FieldTypeNumber: numberValue,
	entity.FieldTypeDate:   dateValue,
	entity.FieldTypeBool: func(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
		return f.FieldValues[field.ID] == "1", 0, true
	},
	entity.FieldTypeTaxonomy:  idsValue,
	entity.FieldTypeList:      listValue,
	entity.FieldTypeReference: idsValue,
	entity.FieldTypeImage:     idsValue,
	entity.FieldTypeFile:      idsValue,
	// The user IDs in order (the picker's hidden input).
	entity.FieldTypeUser: func(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
		ids := ParseIDList(f.FieldValues[field.ID])
		return ids, 0, len(ids) > 0
	},
	entity.FieldTypeLink: func(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
		// Checked already (Validate).
		links := f.FieldLinks[field.ID]
		return links, 0, len(links) > 0
	},
	entity.FieldTypeLocation: func(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
		out := locations(f.FieldLocations[field.ID])
		return out, 0, len(out) > 0
	},
	entity.FieldTypeComponents: func(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
		// The components in the form's order; none - the node's are deleted.
		items := []entity.Component{}
		for _, in := range f.FieldComponents[field.ID] {
			items = append(items, in.Item)
		}
		return items, 0, true
	},
	entity.FieldTypeGroup: nil,
}

// Values - the values of fields from the form, resolved and checked
// (Validate), and the text formats of the texts having one; by field
// instance ID.
func (f *DynamicForm) Values(fields entity.FieldInstanceDefs) (map[int]any, map[int]int) {
	values := make(map[int]any, len(fields))
	textFormats := make(map[int]int)
	for _, field := range fields {
		value := fieldValues[field.FieldType]
		if value == nil {
			continue
		}
		v, format, ok := value(f, field)
		if !ok {
			continue
		}
		values[field.ID] = v
		if format > 0 {
			textFormats[field.ID] = format
		}
	}
	return values, textFormats
}

// textValue - a text, its HTML sanitized: by its text format
// (TextFormatValues; none usable - the strict sanitizer, never
// unsanitized), or the allowlist of the old safe_html or wysiwyg widget.
func textValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	raw := f.FieldValues[field.ID]
	if raw == "" {
		return nil, 0, false
	}
	switch {
	case len(field.AllowedTextFormatIDs()) > 0:
		if tf, ok := f.TextFormatValues[field.ID]; ok {
			return htmlsanitize.SanitizeWithFormat(raw, tf.AllowedTags, tf.AllowClassAttribute), tf.ID, true
		}
		return htmlsanitize.Sanitize(raw), 0, true
	case field.Widget() == entity.WidgetSafeHTML:
		// Sanitized on save: this widget accepts hand-typed HTML, so it
		// goes through the same allowlist as forum/comment input.
		return htmlsanitize.Sanitize(raw), 0, true
	case field.Widget() == entity.WidgetWYSIWYG:
		return htmlsanitize.SanitizeEditor(raw), 0, true
	}
	return raw, 0, true
}

// trimmedValue - an e-mail address, a phone number: as typed, trimmed.
func trimmedValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	raw := strings.TrimSpace(f.FieldValues[field.ID])
	return raw, 0, raw != ""
}

// numberValue - a number as the field keeps them: whole, or to its
// decimals.
func numberValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	raw := strings.TrimSpace(f.FieldValues[field.ID])
	if raw == "" {
		return nil, 0, false
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, 0, false
	}
	return field.RoundNumber(n), 0, true
}

// dateValue - a date (time.Time), one with a time or an end
// (entity.DateValue) or several ([]entity.DateValue): FieldDates.
func dateValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	dates := f.FieldDates[field.ID]
	switch {
	case field.DateList():
		return dates, 0, len(dates) > 0
	case field.DateRich():
		if len(dates) == 0 {
			return nil, 0, false
		}
		return dates[0], 0, true
	}
	raw := f.FieldValues[field.ID]
	if raw == "" {
		return nil, 0, false
	}
	t, err := time.Parse("2006-01-02", raw)
	return t, 0, err == nil
}

// idsValue - an ID, or several (a field with several values; a user
// field's always), from the comma-joined raw value.
func idsValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	raw := f.FieldValues[field.ID]
	if !field.Multiple() {
		n, err := strconv.Atoi(raw)
		return n, 0, err == nil && n > 0
	}
	var ids []int
	for _, tok := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(tok)); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	return ids, 0, len(ids) > 0
}

// listValue - a list's value, or its several ([]string).
func listValue(f *DynamicForm, field entity.FieldInstanceDef) (any, int, bool) {
	raw := f.FieldValues[field.ID]
	if raw == "" {
		return nil, 0, false
	}
	if !field.Multiple() {
		return raw, 0, true
	}
	var vals []string
	for _, tok := range strings.Split(raw, ",") {
		if tok = strings.TrimSpace(tok); tok != "" {
			vals = append(vals, tok)
		}
	}
	return vals, 0, len(vals) > 0
}
