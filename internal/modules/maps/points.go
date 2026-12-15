package maps

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// viewMapLimit - the most items of a View one map shows (its first, in
// the View's order).
const viewMapLimit = 1000

// errNoMap - the block's settings no longer make a map: its View or its
// location field is gone (or not one any more).
var errNoMap = errors.New("the map block's View or location field is gone")

// viewPoints - the markers of the View map block p: what its View's
// display finds for ctx's visitor with the filters in query (the page's
// address), each location of the block's field a marker, labelled by its
// label field; found - how many the View finds, more - past
// viewMapLimit. errNoMap (or ErrEntityNotFound, the display not shown) -
// nothing to show.
func (s *Service) viewPoints(ctx context.Context, p modulekit.BlockPlacement, query map[string]string) (points []point, found int, more bool, err error) {
	displayID, err := strconv.Atoi(p.PluginSetting(modulekit.PluginBlockTargetKey))
	if err != nil {
		return nil, 0, false, errNoMap
	}
	locations, _, err := s.catalogue(ctx, modulekit.FieldTypeLocation)
	if err != nil {
		return nil, 0, false, err
	}
	location, ok := storage(locations, p.PluginSetting(settingLocation))
	if !ok {
		return nil, 0, false, errNoMap
	}
	fields := modulekit.FieldInstanceDefs{instance(location)}
	labels, _, err := s.catalogue(ctx, labelTypes...)
	if err != nil {
		return nil, 0, false, err
	}
	label, labelled := storage(labels, p.PluginSetting(settingLabel))
	if labelled {
		fields = append(fields, instance(label))
	}
	nodes, found, err := s.views.Found(ctx, displayID, query, viewMapLimit)
	if err != nil {
		return nil, 0, false, fmt.Errorf("finding the map's items (display %v): %w", displayID, err)
	}
	ids := make([]int, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	values, err := s.types.FieldValuesForNodes(ctx, ids, fields)
	if err != nil {
		return nil, 0, false, fmt.Errorf("reading the map's locations (display %v): %w", displayID, err)
	}
	points = []point{}
	for _, n := range nodes {
		text := ""
		if labelled {
			text = modulekit.FieldValueText(ctx, fields[1], values[n.ID][label.ID])
		}
		for _, l := range modulekit.Locations(values[n.ID][location.ID]) {
			points = append(points, point{Lat: l.Lat, Lng: l.Lng, Title: n.Title, Address: l.Address, URL: n.URL(), Label: text})
		}
	}
	return points, found, found > len(nodes), nil
}

// storage - the field of fields whose id is value.
func storage(fields []modulekit.FieldStorageDef, value string) (modulekit.FieldStorageDef, bool) {
	id, err := strconv.Atoi(value)
	if err != nil {
		return modulekit.FieldStorageDef{}, false
	}
	for _, f := range fields {
		if f.ID == id {
			return f, true
		}
	}
	return modulekit.FieldStorageDef{}, false
}

// instance - a field of the catalogue read as an instance of its own
// (ContentTypeService.FieldValuesForNodes, FieldValueText: its settings
// are the catalogue's).
func instance(f modulekit.FieldStorageDef) modulekit.FieldInstanceDef {
	return modulekit.FieldInstanceDef{ID: f.ID, FieldStorageID: f.ID, MachineName: f.MachineName, FieldType: f.FieldType, Config: f.Config}
}
