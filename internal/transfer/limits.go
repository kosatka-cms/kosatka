package transfer

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql/schema"
	"gopkg.in/yaml.v3"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/migrate"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// stored - where the site keeps a kind of things: the table's columns;
// keys - the file's key of one named otherwise there.
type stored struct {
	columns []*schema.Column
	keys    map[string]string
	// in - the keys whose settings are of the same table; rows - the keys
	// of lists kept in tables of their own.
	in   []string
	rows map[string]stored
}

// displayKeys - stored.keys of a View's display.
var displayKeys = map[string]string{
	"base_entity": "base", "view_id": "view", "machine_name": "name", "url_path": "path", "display_type": "type", "status": "enabled",
	"override_settings": "follows", "override_filters": "follows", "override_sort": "follows", "override_fields": "follows",
	"attach_content_types": "content_types", "attach_weight": "weight", "attach_title": "title", "attach_show_title": "show_title",
	"term_vocabularies": "vocabularies", "profile_tab_path": "tab_path", "profile_tab_access": "tab_access", "theme_template": "template",
	"display_style": "style", "grid_columns": "columns", "skip_items": "skip", "each_date_field_storage_id": "each_date", "show_pagination": "pager", "pagination_ajax": "pager_ajax",
	"show_total": "total", "count_content_types": "count_types", "term_link_display_id": "link_view", "show_glossary": "glossary", "glossary_field_storage_id": "glossary_field", "group_by_field": "group_by", "group_date_format": "group_dates",
	"header_text": "header", "footer_text": "footer", "overflow_header_text": "overflow_header", "custom_css": "css",
	"carousel_slides_per_view": "slides", "carousel_autoplay": "autoplay", "carousel_loop": "loop", "carousel_show_navigation": "navigation",
	"carousel_show_pagination": "pagination", "carousel_link_field_storage_id": "link_field", "carousel_effect": "effect",
}

// viewRows - stored.rows of a View and its displays.
var viewRows = map[string]stored{
	"filters": {columns: migrate.ViewFiltersColumns, keys: map[string]string{
		"field_storage_id": "field", "via_field_storage_id": "in", "builtin_field": "builtin", "value_is_relative": "relative", "exposed_param": "exposed",
		"option_image_field_storage_id": "option_image",
	}},
	"sorts": {columns: migrate.ViewSortsColumns, keys: map[string]string{"field_storage_id": "field", "builtin_field": "builtin", "exposed_key": "exposed"}},
	"fields": {columns: migrate.ViewFieldsColumns, keys: map[string]string{
		"field_storage_id": "field", "builtin_field": "builtin", "tag_format": "tags", "image_display": "images", "rewrite_html": "rewrite",
		"exclude_from_display": "excluded", "fallback_field_key": "fallback",
	}},
}

// storage - where each kind of things is kept. A setting of a file that is
// a thing's name there is its ID here: its column has no length.
var storage = map[Kind]stored{
	KindDateFormat: {columns: migrate.DateFormatsColumns, keys: map[string]string{"machine_name": "name"}},
	KindImageStyle: {columns: migrate.ImageStylesColumns},
	KindTextFormat: {columns: migrate.TextFormatsColumns, keys: map[string]string{
		"machine_name": "name", "status": "enabled", "allow_class_attribute": "allow_class", "has_rich_editor": "rich_editor",
		"tinymce_plugins": "plugins", "tinymce_toolbar": "toolbar", "max_file_size_bytes": "max_file_size",
		"editor_hidden_headings": "hidden_headings",
	}},
	KindRole:         {columns: migrate.RolesColumns, keys: map[string]string{"description": "label"}},
	KindProfileField: {columns: migrate.UserFieldsColumns, keys: map[string]string{"machine_name": "name"}},
	KindVocabulary: {columns: migrate.TaxonomyVocabularyColumns, keys: map[string]string{
		"slug": "name", "name": "label", "term_path_prefix": "path", "public_term_pages": "term_pages",
	}},
	KindTerm: {columns: migrate.TaxonomyTermDataColumns, keys: map[string]string{"parent_id": "parent"}},
	KindContentType: {columns: migrate.ContentTypesColumns, keys: map[string]string{
		"machine_name": "name", "path_pattern": "path", "status": "enabled", "default_comment_mode": "comments",
		"default_promote": "promote", "default_sticky": "sticky", "default_publishing": "publishing",
		"no_preview": "preview", "embedded": "field_set", "vocabulary_id": "vocabulary",
	}},
	KindField: {columns: migrate.FieldStoragesColumns, keys: map[string]string{"machine_name": "name", "field_type": "type", "config": "settings"}},
	KindTypeField: {columns: migrate.FieldInstancesColumns, keys: map[string]string{
		"field_storage_id": "field", "config": "settings", "parent_group_id": "page_group", "form_group_id": "form_group",
		"usable_in_form": "group_in_form", "usable_in_detail": "group_on_page",
		"detail_formatter": "formatter", "detail_layout": "layout",
	}},
	KindView:    {columns: slices.Concat(migrate.ViewsColumns, migrate.ViewDisplaysColumns), keys: displayKeys, in: []string{"settings", "carousel"}, rows: viewRows},
	KindDisplay: {columns: migrate.ViewDisplaysColumns, keys: displayKeys, in: []string{"settings", "carousel"}, rows: viewRows},
	KindMenu:    {columns: migrate.MenusColumns, keys: map[string]string{"machine_name": "name"}},
	KindMenuLink: {columns: migrate.MenuLinksColumns, keys: map[string]string{
		"link_url": "url", "link_node_id": "content", "link_term_id": "term", "link_view_id": "view", "parent_id": "links",
	}},
	KindBlock: {columns: migrate.BlocksColumns, keys: map[string]string{"machine_name": "name", "text_format_id": "text_format", "status": "enabled"}},
	KindPlacement: {columns: migrate.BlockPlacementsColumns, keys: map[string]string{
		"block_id": "block", "plugin_id": "plugin", "plugin_config": "settings", "view_display_id": "view", "menu_id": "menu",
		"menu_start_level": "menu_start", "menu_levels_to_show": "menu_depth", "visibility_scope": "scope", "visibility_content_type": "content_types",
		"visibility_pages": "pages", "visibility_pages_mode": "pages_mode", "visibility_roles": "roles",
	}},
	KindSEOTemplate: {columns: migrate.SeoTemplatesColumns, keys: map[string]string{
		"scope": "pages", "title_template": "title", "description_template": "description", "image_template": "image",
	}},
	KindSEORule: {columns: migrate.SeoRulesColumns, keys: map[string]string{
		"field_storage_id": "field", "term_ids": "terms", "title_template": "title", "description_template": "description",
	}},
	KindBreadcrumb: {columns: migrate.BreadcrumbRulesColumns, keys: map[string]string{"field_storage_id": "field", "term_ids": "terms", "menu_link_id": "link"}},
	KindSearchType: {columns: migrate.SearchTypesColumns, keys: map[string]string{
		"node_type": "content_type", "result_limit": "limit", "badge_vocabulary_id": "badge_vocabulary",
	}},
	KindSearch: {columns: migrate.SearchSettingsColumns},
}

// key - the file's key of the column.
func (s stored) key(column string) string {
	if k, ok := s.keys[column]; ok {
		return k
	}
	return column
}

// checkLengths - the thing's texts fit where the site keeps them: an old
// site may have longer ones than it takes now.
func checkLengths(p *Messages, e entry) error {
	data, err := yaml.Marshal(e.value)
	if err != nil {
		return err
	}
	tree := map[string]any{}
	if err := yaml.Unmarshal(data, &tree); err != nil {
		return err
	}
	storage[e.kind].checkLengths(p, "", tree)
	return nil
}

func (s stored) checkLengths(p *Messages, path string, tree map[string]any) {
	longest := map[string]int{}
	for _, c := range s.columns {
		if c.Size > 0 && c.Size < math.MaxInt32 {
			longest[s.key(c.Name)] = int(c.Size)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(tree)) {
		switch v := tree[key].(type) {
		case string:
			if n := utf8.RuneCountInString(v); longest[key] > 0 && n > longest[key] {
				p.add(i18n.Errorf("@key: @count characters, at most @max", "@key", path+key, "@count", n, "@max", longest[key]))
			}
		case map[string]any:
			if slices.Contains(s.in, key) {
				s.checkLengths(p, path+key+".", v)
			}
		case []any:
			rows, ok := s.rows[key]
			for i, row := range v {
				if r, isMap := row.(map[string]any); ok && isMap {
					rows.checkLengths(p, fmt.Sprintf("%s%s %d: ", path, key, i+1), r)
				}
			}
		}
	}
}
