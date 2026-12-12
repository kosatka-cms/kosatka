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
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/blockdef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/blockplacementdef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/breadcrumbruledef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/dateformat"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldinstancedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldstoragedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/imagestyle"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/menudef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/menulinkdef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/role"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/searchsettings"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/searchtype"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/seorule"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/seotemplate"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/textformatdef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/userfield"
	viewdef "github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/view"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewdisplaydef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewfielddef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewfilterdef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewsortdef"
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

// TestColumnsKnown - every column of the settings' tables is in the file or
// left out of it on purpose: a new setting of the engine's isn't forgotten.
func TestColumnsKnown(t *testing.T) {
	const own = "the site's own"
	// to - the file's key of a column ("" - the same), left - why a column
	// isn't there.
	for _, table := range []struct {
		columns []string
		in      any
		to      map[string]string
		left    map[string]string
	}{
		{dateformat.Columns, DateFormat{}, map[string]string{"machine_name": "name"}, nil},
		{imagestyle.Columns, ImageStyle{}, nil, nil},
		{textformatdef.Columns, TextFormat{}, map[string]string{
			"machine_name": "name", "status": "enabled", "allow_class_attribute": "allow_class", "has_rich_editor": "rich_editor",
			"tinymce_plugins": "plugins", "tinymce_toolbar": "toolbar", "max_file_size_bytes": "max_file_size",
		}, nil},
		{taxonomyvocabulary.Columns, Vocabulary{}, map[string]string{
			"slug": "name", "name": "label", "term_path_prefix": "path", "public_term_pages": "term_pages",
		}, nil},
		{taxonomytermdata.Columns, Term{}, map[string]string{"parent_id": "parent"}, map[string]string{"vid": "the vocabulary it is in"}},
		{fieldstoragedef.Columns, Field{}, map[string]string{"machine_name": "name", "field_type": "type", "config": "settings"}, nil},
		{contenttypedef.Columns, ContentType{}, map[string]string{
			"machine_name": "name", "path_pattern": "path", "status": "enabled", "default_comment_mode": "comments",
			"default_promote": "promote", "default_sticky": "sticky", "default_publishing": "publishing",
			"no_preview": "preview", "embedded": "field_set",
		}, nil},
		{fieldinstancedef.Columns, TypeField{}, map[string]string{
			"field_storage_id": "field", "config": "settings", "parent_group_id": "page_group", "form_group_id": "form_group",
			"usable_in_form": "group_in_form", "usable_in_detail": "group_on_page",
			"detail_formatter": "formatter", "detail_layout": "layout",
		}, map[string]string{"content_type_id": "the type it is in", "default_image_id": "a file (LeftOut)"}},
		{viewdef.Columns, View{}, map[string]string{"machine_name": "name"}, nil},
		{viewdisplaydef.Columns, ViewDisplay{}, map[string]string{
			"base_entity": "base", "view_id": "view", "machine_name": "name", "url_path": "path", "display_type": "type", "status": "enabled",
			"override_settings": "follows", "override_filters": "follows", "override_sort": "follows", "override_fields": "follows",
			"attach_content_types": "content_types", "attach_weight": "weight", "attach_title": "title", "attach_show_title": "show_title",
			"term_vocabularies": "vocabularies", "profile_tab_path": "tab_path", "profile_tab_access": "tab_access", "theme_template": "template",
			"display_style": "style", "grid_columns": "columns", "skip_items": "skip", "show_pagination": "pager", "pagination_ajax": "pager_ajax",
			"show_glossary": "glossary", "glossary_field_storage_id": "glossary_field", "group_by_field": "group_by", "group_date_format": "group_dates",
			"header_text": "header", "footer_text": "footer", "overflow_header_text": "overflow_header", "custom_css": "css",
			"carousel_slides_per_view": "slides", "carousel_autoplay": "autoplay", "carousel_loop": "loop", "carousel_show_navigation": "navigation",
			"carousel_show_pagination": "pagination", "carousel_link_field_storage_id": "link_field", "carousel_effect": "effect",
		}, map[string]string{"is_default": "the View's own settings", "published_snapshot": "published when applied", "published_at": "published when applied"}},
		{viewfilterdef.Columns, ViewFilter{}, map[string]string{
			"field_storage_id": "field", "via_field_storage_id": "in", "builtin_field": "builtin", "value_is_relative": "relative", "exposed_param": "exposed",
		}, map[string]string{"view_display_id": "the display it is of", "sort_order": "the place in the list"}},
		{viewsortdef.Columns, ViewSort{}, map[string]string{"field_storage_id": "field", "builtin_field": "builtin", "exposed_key": "exposed"},
			map[string]string{"view_display_id": "the display it is of", "sort_order": "the place in the list"}},
		{viewfielddef.Columns, ViewField{}, map[string]string{
			"field_storage_id": "field", "builtin_field": "builtin", "tag_format": "tags", "image_display": "images", "rewrite_html": "rewrite",
			"exclude_from_display": "excluded", "fallback_field_key": "fallback",
		}, map[string]string{"view_display_id": "the display it is of", "sort_order": "the place in the list"}},
		{menudef.Columns, Menu{}, map[string]string{"machine_name": "name"}, nil},
		{menulinkdef.Columns, MenuLink{}, map[string]string{
			"link_url": "url", "link_node_id": "content", "link_term_id": "term", "link_view_id": "view", "parent_id": "links",
		}, map[string]string{"menu_id": "the menu it is in", "link_type": "by the target it has"}},
		{blockdef.Columns, Block{}, map[string]string{"machine_name": "name", "text_format_id": "text_format", "status": "enabled"}, nil},
		{blockplacementdef.Columns, BlockPlacement{}, map[string]string{
			"block_id": "block", "plugin_id": "plugin", "plugin_config": "settings", "view_display_id": "view", "menu_id": "menu",
			"menu_start_level": "menu_start", "menu_levels_to_show": "menu_depth", "visibility_scope": "scope", "visibility_content_type": "content_types",
			"visibility_pages": "pages", "visibility_pages_mode": "pages_mode", "visibility_roles": "roles",
		}, map[string]string{"placement_type": "by what it places"}},
		{role.Columns, Role{}, map[string]string{"description": "label"}, nil},
		{userfield.Columns, ProfileField{}, map[string]string{"machine_name": "name"}, nil},
		{seotemplate.Columns, SEOTemplate{}, map[string]string{
			"scope": "pages", "title_template": "title", "description_template": "description", "image_template": "image",
		}, nil},
		{seorule.Columns, SEORule{}, map[string]string{
			"field_storage_id": "field", "term_ids": "terms", "title_template": "title", "description_template": "description",
		}, nil},
		{breadcrumbruledef.Columns, BreadcrumbRule{}, map[string]string{"field_storage_id": "field", "term_ids": "terms", "menu_link_id": "link"}, nil},
		{searchtype.Columns, SearchType{}, map[string]string{"node_type": "content_type", "result_limit": "limit", "badge_vocabulary_id": "badge_vocabulary"}, nil},
		{searchsettings.Columns, Search{}, nil, nil},
	} {
		typ := reflect.TypeOf(table.in)
		keys := map[string]bool{}
		yamlKeys(typ, keys)
		for _, skip := range []string{"id", "created_by", "created_at", "updated_at"} {
			if table.left == nil {
				table.left = map[string]string{}
			}
			table.left[skip] = own
		}
		for _, c := range table.columns {
			key := c
			if to, ok := table.to[c]; ok {
				key = to
			}
			if table.left[c] == "" && !keys[key] {
				t.Errorf("%s: the column %s is neither in the file nor left out of it here", typ.Name(), c)
			}
		}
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
	f.LeftOut = []LeftOut{{SectionContentTypes, "dish.club_photo", "default file"}}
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
