package maps

import (
	"github.com/kosatka-cms/kosatka/internal/modules/maps/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// Wire - the module's way of showing a location field (a map), its
// script picking a location's point in the content form, the View map
// block, the settings page.
func Wire(d modulekit.Deps) modulekit.Parts {
	logger := d.Logger.With("component", "maps")
	service := NewService(NewRepo(d.DB), d.Views, d.ContentTypes, logger)
	modulekit.AddFieldFormatter(service.FieldFormatter(d.Templates))
	modulekit.AddFieldScript(modulekit.FieldScript{Module: manifest.Name, FieldType: modulekit.FieldTypeLocation, Script: "maps_field"})
	modulekit.SetPluginBlockTargets(manifest.PluginBlockViewMap, service.blockTargets)
	modulekit.SetPluginBlockSettings(manifest.PluginBlockViewMap, service.blockSettings)
	modulekit.SetPluginBlockData(manifest.PluginBlockViewMap, service.blockData)
	c := NewController(modulekit.NewBaseController(d.Base), service, d.RefreshBlocks)
	return modulekit.Parts{
		Routes: func(r modulekit.Routes) { RegisterRoutes(r.Mux, r.Store, c, r.AdminOnly) },
	}
}
