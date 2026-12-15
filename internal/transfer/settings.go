package transfer

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// settingKind - what a setting's value is.
type settingKind int

const (
	boolSetting settingKind = iota
	// intSetting - a whole number, not negative; 0 - as if it weren't
	// there, unless the setting says otherwise (zero).
	intSetting
	numberSetting
	stringSetting
	listSetting
	// optionsSetting - a list field's options: a list of {value, label}.
	optionsSetting
)

// reference - what a setting's value names: in the file by name, in the
// site's config by ID (or, a type, by name).
type reference int

const (
	noReference reference = iota
	vocabularyReference
	textFormatReference
	roleReference
	typeReference
	fieldSetReference
	dateFormatReference
)

// fieldSetting - a setting of a field: key - in the file, config - its key
// in the site's config when another; types - the field types that have it;
// check - what else is wrong with a value of the right kind.
type fieldSetting struct {
	key    string
	config string
	types  []entity.ContentTypeFieldType
	kind   settingKind
	zero   bool
	ref    reference
	check  func(v any) error
}

// configKey - the setting's key in the site's config.
func (s fieldSetting) configKey() string {
	if s.config != "" {
		return s.config
	}
	return s.key
}

// fieldTypes - a list of field types, for the tables below.
func fieldTypes(types ...entity.ContentTypeFieldType) []entity.ContentTypeFieldType { return types }

// withFiles - the types whose values are uploaded files.
var withFiles = fieldTypes(entity.FieldTypeImage, entity.FieldTypeFile)

// storageSettings - the settings a field has wherever it is
// (entity.FieldStorageDef.Config). A new one of the engine's goes here or
// in instanceSettings, else a file leaves it out (TestFieldSettingsKnown).
var storageSettings = []fieldSetting{
	{key: "multiple", kind: boolSetting, types: multipleTypes()},
	{key: "symmetric", kind: boolSetting, types: fieldTypes(entity.FieldTypeReference)},
	{key: "target", config: "target_content_type", kind: listSetting, ref: typeReference, types: fieldTypes(entity.FieldTypeReference)},
	{key: "max_len", kind: intSetting, types: fieldTypes(entity.FieldTypeText)},
	{key: "pattern", kind: stringSetting, types: fieldTypes(entity.FieldTypeText), check: checkPattern},
	{key: "pattern_message", kind: stringSetting, types: fieldTypes(entity.FieldTypeText)},
	{key: "number_kind", kind: stringSetting, types: fieldTypes(entity.FieldTypeNumber), check: oneOf(entity.NumberInteger, entity.NumberDecimal)},
	{key: "decimals", kind: intSetting, zero: true, types: fieldTypes(entity.FieldTypeNumber), check: checkDecimals},
	{key: "min", kind: numberSetting, types: fieldTypes(entity.FieldTypeNumber)},
	{key: "max", kind: numberSetting, types: fieldTypes(entity.FieldTypeNumber)},
	{key: "prefix", kind: stringSetting, types: fieldTypes(entity.FieldTypeNumber), check: checkAffix},
	{key: "suffix", kind: stringSetting, types: fieldTypes(entity.FieldTypeNumber), check: checkAffix},
	{key: "ungrouped", kind: boolSetting, types: fieldTypes(entity.FieldTypeNumber)},
	{key: "email_plain", kind: boolSetting, types: fieldTypes(entity.FieldTypeEmail)},
	{key: "date_time", kind: stringSetting, types: fieldTypes(entity.FieldTypeDate), check: oneOf(entity.DatePartOptional, entity.DatePartRequired)},
	{key: "date_end", kind: stringSetting, types: fieldTypes(entity.FieldTypeDate), check: oneOf(entity.DatePartOptional, entity.DatePartRequired)},
	{key: "options", config: "allowed_values", kind: optionsSetting, types: fieldTypes(entity.FieldTypeList)},
	{key: "vocabulary", config: "vocabulary_id", kind: stringSetting, ref: vocabularyReference, types: fieldTypes(entity.FieldTypeTaxonomy)},
	{key: "link_title", kind: stringSetting, types: fieldTypes(entity.FieldTypeLink), check: oneOf(entity.LinkTitleOptional, entity.LinkTitleRequired)},
	{key: "allowed_hosts", kind: listSetting, types: fieldTypes(entity.FieldTypeLink), check: checkHosts},
	{key: "user_roles", kind: listSetting, ref: roleReference, types: fieldTypes(entity.FieldTypeUser)},
	{key: "component_types", kind: listSetting, ref: fieldSetReference, types: fieldTypes(entity.FieldTypeComponents)},
}

// instanceSettings - the settings a field has on one content type
// (entity.FieldInstanceDef.WidgetConfig).
var instanceSettings = []fieldSetting{
	{key: "widget", kind: stringSetting, types: fieldTypes(entity.FieldTypeText), check: oneOf(entity.WidgetInput, entity.WidgetTextarea, entity.WidgetSafeHTML, entity.WidgetWYSIWYG)},
	{key: "widget", kind: stringSetting, types: fieldTypes(entity.FieldTypeList), check: oneOf(entity.WidgetSelect, entity.WidgetRadio, entity.WidgetCheckboxes)},
	{key: "widget", kind: stringSetting, types: fieldTypes(entity.FieldTypeTaxonomy), check: oneOf(entity.WidgetAutocomplete, entity.WidgetSelect, entity.WidgetRadio, entity.WidgetCheckboxes)},
	{key: "text_formats", config: "allowed_text_formats", kind: listSetting, ref: textFormatReference, types: fieldTypes(entity.FieldTypeText)},
	{key: "time_format", kind: stringSetting, ref: dateFormatReference, types: fieldTypes(entity.FieldTypeDate)},
	{key: "date_range_full", kind: boolSetting, types: fieldTypes(entity.FieldTypeDate)},
	{key: "max_values", kind: intSetting, types: fieldTypes(entity.FieldTypeDate, entity.FieldTypeLink, entity.FieldTypeLocation, entity.FieldTypeUser, entity.FieldTypeImage, entity.FieldTypeFile, entity.FieldTypeComponents)},
	{key: "allowed_extensions", kind: listSetting, types: withFiles},
	{key: "max_filesize_bytes", kind: intSetting, types: withFiles},
	{key: "max_resolution_width", kind: intSetting, types: withFiles},
	{key: "max_resolution_height", kind: intSetting, types: withFiles},
	{key: "min_resolution_width", kind: intSetting, types: withFiles},
	{key: "min_resolution_height", kind: intSetting, types: withFiles},
	{key: "file_directory", kind: stringSetting, types: withFiles, check: checkDirectory},
	{key: "private_files", kind: boolSetting, types: withFiles},
	{key: "media_source", kind: stringSetting, types: withFiles, check: oneOf(entity.MediaSourceUpload, entity.MediaSourceLibrary)},
}

// multipleTypes - the field types that may hold several values.
func multipleTypes() []entity.ContentTypeFieldType {
	var out []entity.ContentTypeFieldType
	for _, t := range allFieldTypes {
		if t.AllowsMultiple() {
			out = append(out, t)
		}
	}
	return out
}

// allFieldTypes - the engine's field types.
var allFieldTypes = fieldTypes(entity.FieldTypeText, entity.FieldTypeNumber, entity.FieldTypeDate, entity.FieldTypeBool,
	entity.FieldTypeTaxonomy, entity.FieldTypeReference, entity.FieldTypeImage, entity.FieldTypeFile, entity.FieldTypeList,
	entity.FieldTypeLink, entity.FieldTypeLocation, entity.FieldTypeUser, entity.FieldTypeEmail, entity.FieldTypePhone, entity.FieldTypeComponents, entity.FieldTypeGroup)

// settingOf - the setting key (in the file, or in the config) of a field of
// type t.
func settingOf(table []fieldSetting, t entity.ContentTypeFieldType, key string, inConfig bool) (fieldSetting, bool) {
	for _, s := range table {
		name := s.key
		if inConfig {
			name = s.configKey()
		}
		if name == key && slices.Contains(s.types, t) {
			return s, true
		}
	}
	return fieldSetting{}, false
}

// oneOf - a check: the value is one of values.
func oneOf[T ~string](values ...T) func(any) error {
	return func(v any) error {
		s, _ := v.(string)
		if slices.Contains(values, T(s)) {
			return nil
		}
		return i18n.Errorf("\"@value\" is none of @list", "@value", s, "@list", listed(values))
	}
}

func checkPattern(v any) error {
	_, err := regexp.Compile(v.(string))
	return err
}

func checkDecimals(v any) error {
	if v.(int) > 6 {
		return i18n.Errorf("0 to 6")
	}
	return nil
}

func checkAffix(v any) error {
	if len([]rune(v.(string))) > 16 {
		return i18n.Errorf("longer than 16 characters")
	}
	return nil
}

func checkHosts(v any) error {
	list := v.([]string)
	if got := entity.ParseHosts(strings.Join(list, " ")); !slices.Equal(got, list) {
		return i18n.Errorf("site names in lower case, without the www")
	}
	return nil
}

func checkDirectory(v any) error {
	if err := files.ValidateFileDirectory(v.(string)); err != nil {
		return err
	}
	return nil
}

// canonSettings brings the numbers to one form, whatever they were read
// from: whole ones to int.
func canonSettings(m map[string]any) {
	for k, v := range m {
		if n, ok := v.(float64); ok && n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			m[k] = int(n)
		}
	}
}

// value - v as the setting's kind has it (bool, int, int or float64,
// string, []string, []any of mappings); an error - it is of another kind.
func (s fieldSetting) value(v any) (any, error) {
	switch s.kind {
	case boolSetting:
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, i18n.Errorf("true or false")
	case intSetting:
		if n, ok := v.(int); ok && n >= 0 {
			return n, nil
		}
		return nil, i18n.Errorf("a whole number, not negative")
	case numberSetting:
		switch v.(type) {
		case int, float64:
			return v, nil
		}
		return nil, i18n.Errorf("a number")
	case stringSetting:
		if t, ok := v.(string); ok {
			return t, nil
		}
		return nil, i18n.Errorf("a text")
	case listSetting:
		if list, ok := stringList(v); ok {
			return list, nil
		}
		return nil, i18n.Errorf("a list of names")
	case optionsSetting:
		return optionList(v)
	}
	return nil, i18n.Errorf("unknown")
}

// empty - the value (value's) is the same as none.
func (s fieldSetting) empty(v any) bool {
	switch x := v.(type) {
	case bool:
		return !x
	case int:
		return x == 0 && s.kind == intSetting && !s.zero
	case string:
		return x == ""
	case []string:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

// stringList - a list of texts, none of them empty.
func stringList(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, len(x))
		for i, item := range x {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

// optionList - a list field's options as the config keeps them.
func optionList(v any) ([]any, error) {
	wrong := i18n.Errorf("a list of {value, label}")
	list, ok := v.([]any)
	if !ok {
		return nil, wrong
	}
	out := make([]any, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, wrong
		}
		value, ok := m["value"].(string)
		label, okLabel := m["label"].(string)
		if !ok || !okLabel || value == "" || len(m) != 2 {
			return nil, wrong
		}
		if seen[value] {
			return nil, i18n.Errorf("the option \"@name\" is there twice", "@name", value)
		}
		seen[value] = true
		out = append(out, map[string]any{"value": value, "label": label})
	}
	return out, nil
}

// optionValues - the values of a list field's options.
func optionValues(settings map[string]any) []string {
	list, _ := settings["options"].([]any)
	var out []string
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if v, ok := m["value"].(string); ok {
				out = append(out, v)
			}
		}
	}
	return out
}

// settingsOf - a field's config as the file's settings, its references by
// name; left - the config's keys the file doesn't take: unknown ones, and
// those whose value isn't one (a vocabulary deleted since). A shared
// setting kept with a type's, or the other way round, means nothing to the
// engine: an old site has many, they aren't told.
func (h *snapshot) settingsOf(table []fieldSetting, t entity.ContentTypeFieldType, config map[string]any) (settings map[string]any, left []string) {
	settings = map[string]any{}
	config = maps.Clone(config)
	canonSettings(config)
	for key, raw := range config {
		s, ok := settingOf(table, t, key, true)
		if !ok {
			if _, elsewhere := settingOf(slices.Concat(storageSettings, instanceSettings), t, key, true); !elsewhere {
				left = append(left, key)
			}
			continue
		}
		raw, whole := h.named(s.ref, raw)
		v, err := s.value(raw)
		if err != nil || !whole {
			left = append(left, key)
		}
		if err == nil && !s.empty(v) {
			settings[s.key] = v
		}
	}
	slices.Sort(left)
	if len(settings) == 0 {
		return nil, left
	}
	return settings, left
}

// configOf - the file's settings as a field's config, its references by ID.
// What config (the field's here) has beyond the settings known stays. The
// settings are checked by then (checkSettings).
func (h *snapshot) configOf(table []fieldSetting, t entity.ContentTypeFieldType, settings, config map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range config {
		if _, known := settingOf(table, t, k, true); !known {
			out[k] = v
		}
	}
	for key, raw := range settings {
		s, ok := settingOf(table, t, key, false)
		if !ok {
			return nil, i18n.Errorf("a field of type @type has no setting \"@key\"", "@type", t, "@key", key)
		}
		v, err := s.value(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		if s.empty(v) {
			continue
		}
		if v, err = h.identified(s.ref, v); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		out[s.configKey()] = v
	}
	return out, nil
}

// named - a config's value with the IDs replaced by names; false - some are
// of nothing here, left out of it.
func (h *snapshot) named(ref reference, v any) (any, bool) {
	switch ref {
	case vocabularyReference:
		id, _ := v.(int)
		name, ok := nameByID(h.vocabularies, id, func(x entity.TaxonomyVocabulary) int { return x.ID })
		return name, ok
	case textFormatReference:
		return namesByID(v, func(id int) (string, bool) {
			return nameByID(h.textFormats, id, func(x entity.TextFormatDef) int { return x.ID })
		})
	case roleReference:
		return namesByID(v, func(id int) (string, bool) {
			return nameByID(h.roles, id, func(x entity.Role) int { return x.ID })
		})
	case typeReference:
		// Comma-separated names in the config.
		s, ok := v.(string)
		var names []string
		for _, n := range strings.Split(s, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
		}
		return names, ok
	}
	return v, true
}

// identified - a file's value (fieldSetting.value's) with the names
// replaced by the site's IDs.
func (h *snapshot) identified(ref reference, v any) (any, error) {
	switch ref {
	case vocabularyReference:
		voc, ok := h.vocabularies[v.(string)]
		if !ok {
			return nil, i18n.Errorf("no vocabulary \"@name\"", "@name", v)
		}
		return voc.ID, nil
	case textFormatReference:
		return idsByName(v.([]string), "text format", func(name string) (int, bool) {
			f, ok := h.textFormats[name]
			return f.ID, ok
		})
	case roleReference:
		return idsByName(v.([]string), "role", func(name string) (int, bool) {
			r, ok := h.roles[name]
			return r.ID, ok
		})
	case typeReference:
		return strings.Join(v.([]string), ","), nil
	}
	if list, ok := v.([]string); ok {
		out := make([]any, len(list))
		for i, s := range list {
			out[i] = s
		}
		return out, nil
	}
	return v, nil
}

// nameByID - the name of the thing with id among things.
func nameByID[T any](things map[string]T, id int, idOf func(T) int) (string, bool) {
	for name, t := range things {
		if idOf(t) == id {
			return name, true
		}
	}
	return "", false
}

// namesByID - the names of a config's list of IDs, in its order; false -
// some have none.
func namesByID(v any, name func(id int) (string, bool)) ([]string, bool) {
	list, ok := v.([]any)
	var out []string
	for _, item := range list {
		var id int
		switch n := item.(type) {
		case float64:
			id = int(n)
		case int:
			id = n
		}
		if s, found := name(id); found {
			out = append(out, s)
		} else {
			ok = false
		}
	}
	return out, ok
}

// idsByName - the IDs of a file's list of names, as the config keeps them.
func idsByName(names []string, what string, id func(name string) (int, bool)) ([]any, error) {
	out := make([]any, len(names))
	for i, n := range names {
		found, ok := id(n)
		if !ok {
			return nil, fmt.Errorf("no %s %q", what, n)
		}
		out[i] = found
	}
	return out, nil
}
