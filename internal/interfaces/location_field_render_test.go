package interfaces

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
)

// withMapFormatter - a module "mapfmt" (on) showing a location field as
// "[map:<locations>]".
func withMapFormatter(t *testing.T) {
	t.Helper()
	service.SetModules(map[string]bool{"mapfmt": true})
	t.Cleanup(func() { service.SetModules(map[string]bool{"mapfmt": false}) })
	service.RegisterFieldFormatter(service.FieldFormatter{Name: "mapfmt_map", Module: "mapfmt", Label: "Map", FieldType: entity.FieldTypeLocation,
		Render: func(_ context.Context, v any, _ entity.FieldLayout) template.HTML {
			return template.HTML(fmt.Sprintf("[map:%d]", len(entity.Locations(v))))
		}})
}

// testLocations - one with an address, one without.
var testLocations = []entity.Location{{Lat: 59.9386, Lng: 30.3141, Address: "Palace Square & arch"}, {Lat: -33.8568, Lng: 151.2153}}

// TestLocationFieldOnNodePage - a location field shows its addresses in
// the compact lines (without one - the coordinates), several as a list; a
// module's formatter shows it in a block of its own while the module is
// on.
func TestLocationFieldOnNodePage(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	field := entity.FieldInstanceDef{ID: 1, MachineName: "offices", Label: "Offices", FieldType: entity.FieldTypeLocation, ShowOnDetail: true, ShowLabel: true,
		Config: map[string]any{"multiple": true}}
	dc := &entity.DynamicContent{Fields: entity.FieldInstanceDefs{field}, Values: map[int]any{1: testLocations}}
	if out, want := renderNodeSections(t, dc), `<div class="field-location-line"><span class="field-list">Offices:</span> <ul class="field-locations"><li class="field-location">Palace Square &amp; arch</li><li class="field-location">-33.8568, 151.2153</li></ul></div>`; !strings.Contains(out, want) {
		t.Errorf("no %s in\n%s", want, out)
	}
	dc.Fields[0].DetailLayout = entity.FieldLayoutFirst
	if out := renderNodeSections(t, dc); strings.Contains(out, "151.2153") || !strings.Contains(out, `<span class="field-location">Palace Square &amp; arch</span>`) {
		t.Errorf("first only: %s", out)
	}

	withMapFormatter(t)
	dc.Fields[0].DetailFormatter, dc.Fields[0].DetailLayout = "mapfmt_map", entity.FieldLayoutAll
	if out := renderNodeSections(t, dc); !strings.Contains(out, `dynamic-field-formatted dynamic-field-name-offices"> <h3>Offices</h3> [map:2] </div>`) {
		t.Errorf("formatter: %s", out)
	}
	service.SetModules(map[string]bool{"mapfmt": false})
	if out := renderNodeSections(t, dc); strings.Contains(out, "[map") || !strings.Contains(out, `class="field-locations"`) {
		t.Errorf("the formatter's module off, not addresses: %s", out)
	}
	dc.Values[1] = []entity.Location{}
	if out := renderNodeSections(t, dc); strings.Contains(out, "Offices") {
		t.Errorf("a field with no locations shows: %s", out)
	}
}

// TestLocationFieldInView - a View's location field: its addresses, linked
// to the content when asked, or its formatter; the texts in a link
// already (a carousel's slide), no map.
func TestLocationFieldInView(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	withMapFormatter(t)
	render := func(style string, config map[string]any) string {
		field := entity.FieldInstanceDef{ID: 3000000, FieldType: entity.FieldTypeLocation, Label: "Offices", MachineName: "offices", Config: config}
		item := views.ContentListItem{
			Node:   entity.Node{ID: 3, Title: "Firm", Slug: "firm"},
			Fields: entity.FieldInstanceDefs{field},
			Values: map[int]any{3000000: testLocations},
		}
		data := map[string]any{"isViewList": true, "listFieldsHead": item.Fields, "displayStyle": style, "gridColumns": 3, "carouselOptions": map[string]any{}, "items": []views.ContentListItem{item}}
		var buf bytes.Buffer
		if err := service.NewTemplateService(false).RenderNamed(&buf, "content", data, "dynamic/list.html", "pagination.html"); err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(buf.String()), " ")
	}
	if out := render("grid", map[string]any{"formatter": "mapfmt_map"}); !strings.Contains(out, "item-field item-field-location item-field-name-offices") || !strings.Contains(out, `<div class="item-field-value">[map:2]</div>`) {
		t.Errorf("formatter: %s", out)
	}
	if out := render("grid", map[string]any{}); !strings.Contains(out, `<div class="item-field-value"><ul class="field-locations">`) {
		t.Errorf("addresses: %s", out)
	}
	if out := render("grid", map[string]any{"formatter": "mapfmt_map", "layout": "first", "link_to": "content"}); !strings.Contains(out, `<a href="/firm" class="item-field-link"> <div class="item-field-value">Palace Square &amp; arch</div> </a>`) {
		t.Errorf("in a link: %s", out)
	}
}

// TestLocationFieldInForm - the content form's location field: a row per
// location (its coordinates and its address) as typed, an empty one
// without any, ↑/↓/✕ and "Add a location" with the limit for several; one
// row, no buttons for one.
func TestLocationFieldInForm(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	render := func(field entity.FieldInstanceDef, value any) string {
		data := map[string]any{
			"title": "Editing: Firm", "contentType": &entity.ContentTypeDef{MachineName: "firm", Label: "Firm"},
			"dc": &entity.DynamicContent{}, "node": &entity.Node{}, "form": form.DynamicForm{Title: "Firm"},
			"formSections": buildFormSections(entity.FieldInstanceDefs{field}),
		}
		for k, v := range componentInputs(map[int]any{}) {
			data[k] = v
		}
		data["values"] = map[int]any{field.ID: value}
		return renderNodeEdit(t, data)
	}
	several := entity.FieldInstanceDef{ID: 7, Label: "Offices", FieldType: entity.FieldTypeLocation,
		Config: map[string]any{"multiple": true}, WidgetConfig: map[string]any{"max_values": float64(3)}}
	out := render(several, displayValues(entity.FieldInstanceDefs{several}, map[int]any{7: testLocations}, nil)[7])
	for _, want := range []string{
		`data-field-locations data-field-rows data-max="3"`,
		`id="field_7" name="field_7_coordinates" value="59.9386, 30.3141"`,
		`name="field_7_address" value="Palace Square &amp; arch"`,
		`name="field_7_coordinates" value="-33.8568, 151.2153"`,
		`data-field-row-remove`,
		`<template data-field-row-template>`,
		`data-field-row-add>+ Add a location</button>`,
		`At most 3 locations.`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("several: no %s in\n%s", want, out)
		}
	}
	if n := strings.Count(out, `id="field_7"`); n != 1 {
		t.Errorf("%d inputs of the label's id, want 1", n)
	}

	one := entity.FieldInstanceDef{ID: 8, Label: "Place", FieldType: entity.FieldTypeLocation}
	out = render(one, nil)
	if !strings.Contains(out, `id="field_8" name="field_8_coordinates" value=""`) || strings.Contains(out, "data-field-row-add") || strings.Contains(out, "data-field-row-remove") {
		t.Errorf("one: %s", out)
	}
	// A form sent back keeps what was typed.
	if out = render(one, []form.LocationInput{{Coordinates: "somewhere", Address: "Palace Square"}}); !strings.Contains(out, `value="somewhere"`) || !strings.Contains(out, `value="Palace Square"`) {
		t.Errorf("sent back: %s", out)
	}
}

// TestLocationFieldScripts - a module's script for location fields (a
// point picked on a map) is loaded by a content form with one while the
// module is on, once for several; not by one without.
func TestLocationFieldScripts(t *testing.T) {
	withMapFormatter(t)
	service.RegisterFieldScript(service.FieldScript{Module: "mapfmt", FieldType: entity.FieldTypeLocation, Script: "picker"})
	place := entity.FieldInstanceDef{ID: 1, FieldType: entity.FieldTypeLocation}
	other := entity.FieldInstanceDef{ID: 2, FieldType: entity.FieldTypeLocation}
	got := fieldEditorScripts(entity.FieldInstanceDefs{place, other})
	if len(got) != 1 || !strings.HasPrefix(got[0], "/static/modules/mapfmt/picker.min.js") {
		t.Errorf("scripts %v", got)
	}
	if got := fieldEditorScripts(entity.FieldInstanceDefs{{ID: 3, FieldType: entity.FieldTypeText}}); len(got) != 0 {
		t.Errorf("a form without a location: %v", got)
	}
	service.SetModules(map[string]bool{"mapfmt": false})
	if got := fieldEditorScripts(entity.FieldInstanceDefs{place}); len(got) != 0 {
		t.Errorf("the module off: %v", got)
	}
}
