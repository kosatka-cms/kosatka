package service

import (
	"context"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// TestFieldValueText - a value as a line of plain text: a number by its
// field's settings (a year's thousands not separated) in the language of
// ctx, a list's choices by their
// labels, a text without its markup, locations by their addresses; the
// other types - nothing.
func TestFieldValueText(t *testing.T) {
	ctx := i18n.WithLang(context.Background(), "en")
	price := entity.FieldInstanceDef{FieldType: entity.FieldTypeNumber, Config: map[string]any{"number_kind": "integer", "prefix": "$"}}
	area := entity.FieldInstanceDef{FieldType: entity.FieldTypeNumber, Config: map[string]any{"number_kind": "decimal", "decimals": float64(1), "suffix": " m²"}}
	year := entity.FieldInstanceDef{FieldType: entity.FieldTypeNumber, Config: map[string]any{"number_kind": "integer", "ungrouped": true}}
	rooms := entity.FieldInstanceDef{FieldType: entity.FieldTypeList, Config: map[string]any{"allowed_values": []any{
		map[string]any{"value": "1", "label": "One room"}, map[string]any{"value": "2", "label": "Two rooms"}}}}
	note := entity.FieldInstanceDef{FieldType: entity.FieldTypeText}
	place := entity.FieldInstanceDef{FieldType: entity.FieldTypeLocation}
	for _, c := range []struct {
		field entity.FieldInstanceDef
		value any
		want  string
	}{
		{price, float64(1250000), "$1,250,000"},
		{price, float64(1150), "$1,150"},
		{year, float64(1958), "1958"},
		{area, float64(54.25), "54.2 m²"},
		{price, nil, ""},
		{rooms, "2", "Two rooms"},
		{rooms, []string{"1", "2", "9"}, "One room, Two rooms, 9"},
		{note, "<p>Near the <b>park</b>,\n quiet</p>", "Near the park, quiet"},
		{place, []entity.Location{{Lat: 1, Lng: 2, Address: "Main street 1"}, {Lat: 3.5, Lng: 4}}, "Main street 1; 3.5, 4"},
		{entity.FieldInstanceDef{FieldType: entity.FieldTypeImage}, []int{1}, ""},
	} {
		if got := FieldValueText(ctx, c.field, c.value); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.field.FieldType, c.value, got, c.want)
		}
	}
}
