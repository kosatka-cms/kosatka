// Package manifest - the maps module's description (Module) and its steps
// (RegisterSteps): its own schema.
package manifest

import (
	"github.com/kosatka-cms/kosatka/internal/modules/maps/ent"
	"github.com/kosatka-cms/kosatka/modulekit/manifestkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Name - the module's machine name.
const Name = "maps"

// AdminPath - the module's settings page.
const AdminPath = "/admin/config/maps"

// PluginBlockViewMap - the map of what a View's display finds, chosen on
// the placement page (its target), with the filters of the page's
// address.
const PluginBlockViewMap manifestkit.PluginBlockID = "view_map"

// Module describes the module.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("Maps"),
		Description: i18n.N("Locations on a map: a location field shown as a map, its point picked on a map in the content form, what a View finds on a map (a block). The map's pictures come from a tile server - OpenStreetMap's unless set otherwise."),
		Category:    manifestkit.CategoryContent,
		CSS:         []string{"leaflet/leaflet", "maps"},
		JS:          []string{"leaflet/leaflet", "markercluster/leaflet.markercluster", "maps"},
		Tables:      []string{"map_settings"},
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("Maps"), Path: AdminPath, Group: manifestkit.AdminGroupModules, Keywords: i18n.N("map, tiles, OpenStreetMap, location, coordinates")}}},
		PluginBlocks:     []manifestkit.ModulePluginBlock{{ID: PluginBlockViewMap, Label: i18n.N("Map of a View")}},
		InstallByDefault: true,
		OffByDefault:     true,
	}
}

// RegisterSteps registers the module's schema.
func RegisterSteps() {
	manifestkit.RegisterSchema(Name, ent.Schema)
}
