package transfer

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/migrate"
)

// fixture - testdata/full.yaml parsed.
func fixture(t *testing.T) *File {
	t.Helper()
	data, err := os.ReadFile("testdata/full.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestColumnsKnown - every column of the settings' tables is in the file,
// or is left out of it for a reason: a setting the engine gets later isn't
// forgotten.
func TestColumnsKnown(t *testing.T) {
	const own = "the site's own"
	const row = "the place in the list"
	// left - why a column isn't in the file.
	check := func(in any, s stored, left map[string]string) {
		typ := reflect.TypeOf(in)
		keys := map[string]bool{}
		yamlKeys(typ, keys)
		columns := map[string]bool{}
		for _, c := range s.columns {
			columns[c.Name] = true
			if slices.Contains([]string{"id", "created_by", "created_at", "updated_at"}, c.Name) || left[c.Name] != "" {
				continue
			}
			if !keys[s.key(c.Name)] {
				t.Errorf("%s: the column %s is neither in the file nor left out of it here", typ.Name(), c.Name)
			}
		}
		for c := range s.keys {
			if !columns[c] {
				t.Errorf("%s: no column %s", typ.Name(), c)
			}
		}
	}
	ofDisplay := map[string]string{"is_default": "the View's own settings", "published_snapshot": "published when applied", "published_at": "published when applied"}
	ofView := maps.Clone(ofDisplay)
	for _, c := range migrate.ViewDisplaysColumns {
		// Those of its other displays: where they are, what they are.
		if _, ok := ofView[c.Name]; !ok {
			ofView[c.Name] = own
		}
	}
	for _, c := range migrate.ViewsColumns {
		delete(ofView, c.Name)
	}
	things := map[Kind]struct {
		in   any
		left map[string]string
	}{
		KindDateFormat:   {DateFormat{}, nil},
		KindImageStyle:   {ImageStyle{}, nil},
		KindTextFormat:   {TextFormat{}, nil},
		KindRole:         {Role{}, nil},
		KindProfileField: {ProfileField{}, nil},
		KindVocabulary:   {Vocabulary{}, nil},
		KindTerm:         {Term{}, map[string]string{"vid": "the vocabulary it is in"}},
		KindField:        {Field{}, nil},
		KindContentType:  {ContentType{}, map[string]string{"vocabulary_id": "a vocabulary's own field set (its terms' fields), not a type"}},
		KindTypeField:    {TypeField{}, map[string]string{"content_type_id": "the type it is in", "default_image_id": "a file (LeftOut)"}},
		KindView:         {View{}, ofView},
		KindDisplay:      {ViewDisplay{}, ofDisplay},
		KindMenu:         {Menu{}, nil},
		KindMenuLink:     {MenuLink{}, map[string]string{"menu_id": "the menu it is in", "link_type": "by the target it has"}},
		KindBlock:        {Block{}, nil},
		KindPlacement:    {BlockPlacement{}, map[string]string{"placement_type": "by what it places"}},
		KindSEOTemplate:  {SEOTemplate{}, nil},
		KindSEORule:      {SEORule{}, nil},
		KindBreadcrumb:   {BreadcrumbRule{}, nil},
		KindSearchType:   {SearchType{}, nil},
		KindSearch:       {Search{}, nil},
	}
	for kind, s := range storage {
		if thing, ok := things[kind]; ok {
			check(thing.in, s, thing.left)
		} else {
			t.Errorf("the %s isn't checked", kind)
		}
	}
	for key, in := range map[string]any{"filters": ViewFilter{}, "sorts": ViewSort{}, "fields": ViewField{}} {
		check(in, viewRows[key], map[string]string{"view_display_id": "the display it is of", "sort_order": row})
	}
	if len(things) != len(storage) {
		t.Errorf("%d kinds are checked, %d are kept", len(things), len(storage))
	}
}

// TestFieldSettingsKnown - every setting of a field the entities read or
// the field's page saves is in storageSettings or instanceSettings.
func TestFieldSettingsKnown(t *testing.T) {
	known := map[string]bool{}
	for _, s := range slices.Concat(storageSettings, instanceSettings) {
		known[s.configKey()] = true
	}
	paths, err := filepath.Glob("../domain/entity/field_*.go")
	if err != nil {
		t.Fatal(err)
	}
	read := regexp.MustCompile(`(?:Config\["|Config, ")([a-z_]+)"`)
	written := regexp.MustCompile(`\bconfig\["([a-z_]+)"\]`)
	found := map[string]bool{}
	for _, p := range append(paths, "../interfaces/admin/content_type_field_types.go", "../interfaces/admin/content_type_field_form.go") {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []*regexp.Regexp{read, written} {
			for _, m := range re.FindAllSubmatch(src, -1) {
				key := string(m[1])
				found[key] = true
				if !known[key] {
					t.Errorf("%s: the setting %q is in neither storageSettings nor instanceSettings", filepath.Base(p), key)
				}
			}
		}
	}
	// The scan sees what it should.
	for _, key := range []string{"vocabulary_id", "min", "max_values", "private_files"} {
		if !found[key] {
			t.Errorf("the scan of the sources misses %q", key)
		}
	}
}

// TestFixtureHasEverySetting - testdata/full.yaml has every key of the
// file's types and every setting of the fields, so the tests on it miss
// none.
func TestFixtureHasEverySetting(t *testing.T) {
	seen := map[string]bool{}
	f := fixture(t)
	for _, e := range f.entries() {
		seeFields(reflect.ValueOf(e.value).Elem(), seen)
		table, typ, settings := storageSettings, entity.ContentTypeFieldType(""), map[string]any(nil)
		switch x := e.value.(type) {
		case *Field:
			typ, settings = x.Type, x.Settings
		case *TypeField:
			table, settings = instanceSettings, x.Settings
			for _, s := range f.Fields {
				if s.Name == x.Field {
					typ = s.Type
				}
			}
		default:
			continue
		}
		for key := range settings {
			if _, ok := settingOf(table, typ, key, false); !ok {
				t.Errorf("%s %s: no setting %q of a %s", e.kind, e.name, key, typ)
			}
			seen[key] = true
		}
		seen["type "+string(typ)] = true
	}
	for name, ok := range seen {
		if !ok {
			t.Errorf("the fixture has no %s", name)
		}
	}
	for _, s := range slices.Concat(storageSettings, instanceSettings) {
		if !seen[s.key] {
			t.Errorf("the fixture has no setting %s", s.key)
		}
	}
	for _, typ := range allFieldTypes {
		if !seen["type "+string(typ)] {
			t.Errorf("the fixture has no field of type %s", typ)
		}
	}
}

// seeFields notes the fields of v the file writes, and of the structs in
// it: whether they are set.
func seeFields(v reflect.Value, seen map[string]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			seeFields(v.Elem(), seen)
		}
	case reflect.Slice:
		for i := range v.Len() {
			seeFields(v.Index(i), seen)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			name := v.Type().Name() + "." + f.Name
			seen[name] = seen[name] || !v.Field(i).IsZero()
			seeFields(v.Field(i), seen)
		}
	}
}

// yamlKeys - the keys the struct typ has in a file, those of the structs
// inside it too.
func yamlKeys(typ reflect.Type, keys map[string]bool) {
	for i := range typ.NumField() {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		key, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		keys[key] = true
		if in := f.Type; in.Kind() == reflect.Struct {
			yamlKeys(in, keys)
		} else if in.Kind() == reflect.Pointer {
			yamlKeys(in.Elem(), keys)
		}
	}
}

// TestWriteParse - a file written is read back the same.
func TestWriteParse(t *testing.T) {
	f := fixture(t)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	got, err := Parse(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, f) {
		t.Errorf("read back:\n%+v\nwant\n%+v", got, f)
	}
}

// TestParseRefuses - not a settings file, a later format, an unknown key or
// section, a name twice or none.
func TestParseRefuses(t *testing.T) {
	head := "format: kosatka-settings\nversion: 1\nsections: [date_formats]\n"
	for _, c := range []struct{ name, text, want string }{
		{"another file", "hello: world\n", "not a file of a Kosatka site's settings"},
		{"a web page", "<html></html>", "not a file of a Kosatka site's settings"},
		{"no YAML", "\tx", "yaml"},
		{"a later format", "format: kosatka-settings\nversion: 2\nengine: v9.0.0\nnew_section: []\n", "engine v9.0.0"},
		{"an unknown key", head + "date_formats: [{name: a, label: A, pattern: Y, colour: red}]\n", "colour"},
		{"an unknown section", "format: kosatka-settings\nversion: 1\nsections: [wallpapers]\n", `unknown section "wallpapers"`},
		{"a name twice", head + "date_formats: [{name: a, label: A, pattern: Y}, {name: a, label: B, pattern: m}]\n", `"a" is there twice`},
		{"a display of a View it hasn't", head + "view_displays: [{name: a, label: A, base: content, type: block, view: news}]\n", `views has no "news"`},
		{"no name", head + "date_formats: [{label: A, pattern: Y}]\n", "without a name"},
	} {
		if _, err := Parse([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := Parse(make([]byte, MaxSize+1)); err == nil {
		t.Error("a file over the limit is read")
	}
}

// TestParseNormalizes - the texts as the admin would save them: a term's
// description without what it may not have.
func TestParseNormalizes(t *testing.T) {
	f, err := Parse([]byte(`format: kosatka-settings
version: 1
sections: [vocabularies]
vocabularies:
  - {name: news, label: " News ", path: "/Our News/", terms: [{slug: news/a, name: A, description: "<p onclick='x()'>Hi<script>alert(1)</script></p>"}]}
`))
	if err != nil {
		t.Fatal(err)
	}
	v := f.Vocabularies[0]
	if v.Label != "News" || v.Path != "our-news" || v.Terms[0].Description != "<p>Hi</p>" {
		t.Errorf("%+v", v)
	}
}

// TestParseOldComponentsField - a components field in a file of an
// engine before 0.3.0 (type "blocks", block_types) reads as one of now.
func TestParseOldComponentsField(t *testing.T) {
	f, err := Parse([]byte(`format: kosatka-settings
version: 1
sections: [content_types]
fields:
  - {name: club_steps, type: blocks, settings: {block_types: [cooking_step], max_values: 3}}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := f.Fields[0]
	want := Field{Name: "club_steps", Type: entity.FieldTypeComponents, Settings: map[string]any{"component_types": []any{"cooking_step"}, "max_values": 3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// TestDifferences - a thing's keys that differ, a nested one by its path;
// what is in it is compared apart.
func TestDifferences(t *testing.T) {
	here := &Field{Name: "a", Type: "text", Settings: map[string]any{"max_len": 10, "pattern": "x"}}
	file := &Field{Name: "a", Type: "text", Settings: map[string]any{"max_len": 20}}
	got, err := differences(here, file)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Difference{{"settings.max_len", "10", "20"}, {"settings.pattern", `"x"`, ""}}; !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	got, err = differences(&Vocabulary{Name: "v", Label: "V", Terms: []Term{{Slug: "a"}}}, &Vocabulary{Name: "v", Label: "V"})
	if err != nil || len(got) != 0 {
		t.Errorf("a vocabulary's terms are compared apart: %+v, %v", got, err)
	}
}

// TestParentsFirst - a term's parent comes before it, the order kept
// otherwise; a loop is told.
func TestParentsFirst(t *testing.T) {
	got, ok := parentsFirst([]Term{{Slug: "c", Parent: "b"}, {Slug: "a"}, {Slug: "b", Parent: "a"}, {Slug: "d", Parent: "elsewhere"}})
	var slugs []string
	for _, x := range got {
		slugs = append(slugs, x.Slug)
	}
	if !ok || !slices.Equal(slugs, []string{"a", "b", "c", "d"}) {
		t.Errorf("%v %v", slugs, ok)
	}
	if _, ok := parentsFirst([]Term{{Slug: "a", Parent: "b"}, {Slug: "b", Parent: "a"}}); ok {
		t.Error("a loop isn't told")
	}
}

// TestKeepSections - only the sections chosen stay, those it has.
func TestKeepSections(t *testing.T) {
	f := fixture(t)
	f.LeftOut = []LeftOut{{Section: SectionContentTypes, Name: "dish.club_photo", Setting: "default file"}}
	f.keepSections([]string{SectionVocabularies, SectionDateFormats})
	kinds := map[Kind]bool{}
	for _, e := range f.entries() {
		kinds[e.kind] = true
	}
	if want := map[Kind]bool{KindDateFormat: true, KindVocabulary: true, KindTerm: true}; !maps.Equal(kinds, want) {
		t.Errorf("%v, want %v", kinds, want)
	}
	if !slices.Equal(f.Sections, []string{SectionDateFormats, SectionVocabularies}) || f.LeftOut != nil {
		t.Errorf("sections %v, left out %v", f.Sections, f.LeftOut)
	}
}
