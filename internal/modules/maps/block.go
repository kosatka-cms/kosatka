package maps

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The View map block's settings (its placement's PluginConfig): the
// location field whose points it shows, the field whose value labels a
// marker ("" - a pin), the map's height in pixels.
const (
	settingLocation = "location"
	settingLabel    = "label"
	settingHeight   = "height"
)

// The map's height: the default and the limits.
const (
	defaultHeight = 420
	minHeight     = 200
	maxHeight     = 1000
)

// labelTypes - the fields a marker's label can be: what reads as a word
// or two (modulekit.FieldValueText).
var labelTypes = []modulekit.ContentTypeFieldType{modulekit.FieldTypeNumber, modulekit.FieldTypeText, modulekit.FieldTypeList}

// blockTargets - what the block can show: each content View's display
// that lists anything ("<View>: <display>" for a View's own displays).
func (s *Service) blockTargets(ctx context.Context) ([]modulekit.PluginBlockTarget, error) {
	displays, err := s.views.Views(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the Views for the map block: %w", err)
	}
	views := map[int]string{}
	for _, d := range displays {
		if d.IsDefault && d.ViewID != nil {
			views[*d.ViewID] = d.Label
		}
	}
	var out []modulekit.PluginBlockTarget
	for _, d := range displays {
		if d.IsDefault || !d.IsContent() {
			continue
		}
		label := d.Label
		if d.ViewID != nil && views[*d.ViewID] != "" && views[*d.ViewID] != d.Label {
			label = views[*d.ViewID] + ": " + d.Label
		}
		out = append(out, modulekit.PluginBlockTarget{Value: strconv.Itoa(d.ID), Label: label})
	}
	slices.SortStableFunc(out, func(a, b modulekit.PluginBlockTarget) int { return cmp.Compare(a.Label, b.Label) })
	return out, nil
}

// catalogue - the site's fields of types, with their names ("<name>
// (<machine name>)"), as a setting's options.
func (s *Service) catalogue(ctx context.Context, types ...modulekit.ContentTypeFieldType) ([]modulekit.FieldStorageDef, []modulekit.PluginBlockTarget, error) {
	all, err := s.types.FieldStorages(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("listing the fields for the map block: %w", err)
	}
	var fields []modulekit.FieldStorageDef
	var ids []int
	for _, f := range all {
		if slices.Contains(types, f.FieldType) {
			fields = append(fields, f)
			ids = append(ids, f.ID)
		}
	}
	names, err := s.types.FieldInstanceLabelsByFieldStorageIDs(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("naming the fields for the map block: %w", err)
	}
	options := make([]modulekit.PluginBlockTarget, len(fields))
	for i, f := range fields {
		label := f.MachineName
		if n := names[f.ID]; n != "" && n != f.MachineName {
			label = n + " (" + f.MachineName + ")"
		}
		options[i] = modulekit.PluginBlockTarget{Value: strconv.Itoa(f.ID), Label: label}
	}
	return fields, options, nil
}

// blockSettings - the block's settings on its placement page.
func (s *Service) blockSettings(ctx context.Context) ([]modulekit.PluginBlockSetting, error) {
	_, locations, err := s.catalogue(ctx, modulekit.FieldTypeLocation)
	if err != nil {
		return nil, err
	}
	_, labels, err := s.catalogue(ctx, labelTypes...)
	if err != nil {
		return nil, err
	}
	location := modulekit.PluginBlockSetting{Key: settingLocation, Label: i18n.T(ctx, "Location field"), Type: modulekit.PluginBlockSettingSelect, Options: locations}
	if len(locations) > 0 {
		location.Default = locations[0].Value
	}
	return []modulekit.PluginBlockSetting{
		location,
		{Key: settingLabel, Label: i18n.T(ctx, "Label on a marker"), Type: modulekit.PluginBlockSettingSelect,
			Options: append([]modulekit.PluginBlockTarget{{Value: "", Label: i18n.T(ctx, "None: a pin")}}, labels...)},
		{Key: settingHeight, Label: i18n.T(ctx, "Height, px"), Type: modulekit.PluginBlockSettingNumber,
			Default: strconv.Itoa(defaultHeight), Min: minHeight, Max: maxHeight},
	}, nil
}

// blockData - the block's map (mapView): its settings (the cache is
// refreshed when they are saved), where its markers come from, its
// height.
func (s *Service) blockData(ctx context.Context, p modulekit.BlockPlacement) (any, error) {
	height, err := strconv.Atoi(p.PluginSetting(settingHeight))
	if err != nil || height < minHeight || height > maxHeight {
		height = defaultHeight
	}
	return mapView{Settings: s.Settings(ctx), Source: fmt.Sprintf("/api/maps/view-map/%d", p.ID), Height: height, Class: "maps-map--view"}, nil
}
