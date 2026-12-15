package maps

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"

	"github.com/kosatka-cms/kosatka/internal/modules/maps/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// formatterMap - the module's way of showing a location field
// (modulekit.FieldFormatter): its points on a map, its addresses under it.
const formatterMap = manifest.Name + "_map"

// The module's templates of a map: fieldTemplate - a location field's
// (fieldBlock; a theme may have its own), mapTemplate - the map itself
// (maps_map, with the View map block: every page parses the blocks).
const (
	fieldTemplate = "maps/field.html"
	fieldBlock    = "maps_field"
	mapTemplate   = "blocks/view_map.html"
)

// point - a marker on a map, as its script reads it (data-maps-points, the
// View map's answer): the place, the item's title and address ("" - the
// address alone), its page ("" - a location field's own point), the
// marker's label ("" - a pin).
type point struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Title   string  `json:"title,omitempty"`
	Address string  `json:"address,omitempty"`
	URL     string  `json:"url,omitempty"`
	Label   string  `json:"label,omitempty"`
}

// mapView - a map as maps_map shows it: Settings (the tiles), Points - the
// markers (JSON; "" - Source gives them), Source - where its script asks
// for them, Height - in pixels (0 - the stylesheet's), Class - its kind.
type mapView struct {
	Settings Settings
	Points   string
	Source   string
	Height   int
	Class    string
}

// FieldFormatter - the module's way of showing a location field.
func (s *Service) FieldFormatter(templates modulekit.TemplateService) modulekit.FieldFormatter {
	return modulekit.FieldFormatter{Name: formatterMap, Module: manifest.Name, Label: i18n.N("Map"),
		FieldType: modulekit.FieldTypeLocation, Render: s.fieldRender(templates)}
}

// fieldRender - a location field's points on one map (the layout "first"
// leaves the first: the core cuts the value before), its addresses
// (coordinates without one) listed under it. "" when it can't be shown:
// the core shows the addresses.
func (s *Service) fieldRender(templates modulekit.TemplateService) func(context.Context, any, modulekit.FieldLayout) template.HTML {
	return func(ctx context.Context, value any, _ modulekit.FieldLayout) template.HTML {
		locations := modulekit.Locations(value)
		if len(locations) == 0 {
			return ""
		}
		points := make([]point, len(locations))
		for i, l := range locations {
			points[i] = point{Lat: l.Lat, Lng: l.Lng, Address: l.Address}
		}
		encoded, err := json.Marshal(points)
		if err != nil {
			modulekit.LogFallback(s.logger, err, "encoding a location field's points (the addresses shown)")
			return ""
		}
		data := map[string]any{
			"Map":                        mapView{Settings: s.Settings(ctx), Points: string(encoded), Class: "maps-map--field"},
			"Locations":                  locations,
			modulekit.RequestLanguageKey: i18n.FromContext(ctx),
		}
		var buf bytes.Buffer
		if err := templates.RenderNamed(&buf, fieldBlock, data, fieldTemplate, mapTemplate); err != nil {
			modulekit.LogFallback(s.logger, err, "rendering a location field's map (the addresses shown)")
			return ""
		}
		return template.HTML(buf.String())
	}
}
