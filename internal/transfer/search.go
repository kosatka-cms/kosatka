package transfer

import (
	"context"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// SearchType - how the search takes the content of a type
// (entity.SearchTypeDef); Enabled false - it doesn't. ContentType may be a
// module's type too. Limit - the most results by the fields. The search
// takes a type that isn't listed by its title and all its text fields.
type SearchType struct {
	ContentType     string   `yaml:"content_type"`
	Enabled         bool     `yaml:"enabled,omitempty"`
	Weight          int      `yaml:"weight,omitempty"`
	Limit           int      `yaml:"limit,omitempty"`
	Label           string   `yaml:"label,omitempty"`
	AllFields       bool     `yaml:"all_fields,omitempty"`
	MatchFields     []string `yaml:"match_fields,omitempty"`
	TitleField      string   `yaml:"title_field,omitempty"`
	SubtitleField   string   `yaml:"subtitle_field,omitempty"`
	ImageField      string   `yaml:"image_field,omitempty"`
	ImageStyle      string   `yaml:"image_style,omitempty"`
	BadgeVocabulary string   `yaml:"badge_vocabulary,omitempty"`
}

// Search - the search's settings (entity.SearchSettings). PlaceholderImage
// - an address; CategoriesMenu - a menu.
type Search struct {
	PlaceholderImage string `yaml:"placeholder_image,omitempty"`
	CategoriesMenu   string `yaml:"categories_menu,omitempty"`
}

// searchName - the name of the only search's settings.
const searchName = "settings"

// readSearch reads the search's settings. What a type's name that is gone -
// a field, an image style - is empty, as its page would save it.
func (s *Site) readSearch(ctx context.Context, h *snapshot) error {
	list, err := s.searchConfig.SearchTypes(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if _, ok := h.types[d.NodeType]; !ok && entity.ModuleNodeTypeLabels()[d.NodeType] == "" {
			continue
		}
		field := func(name string, t entity.ContentTypeFieldType) string {
			if f, ok := h.typeFields[typeFieldName(d.NodeType, name)]; ok && f.FieldType == t {
				return name
			}
			return ""
		}
		t := SearchType{
			ContentType: d.NodeType, Enabled: d.Enabled, Weight: d.Weight, Limit: d.Limit, Label: d.Label, AllFields: d.AllFields,
			TitleField: field(d.TitleField, entity.FieldTypeText), SubtitleField: field(d.SubtitleField, entity.FieldTypeText),
			ImageField: field(d.ImageField, entity.FieldTypeImage),
		}
		for _, name := range d.MatchFields {
			if field(name, entity.FieldTypeText) != "" {
				t.MatchFields = append(t.MatchFields, name)
			}
		}
		if _, ok := h.imageStyles[d.ImageStyle]; ok {
			t.ImageStyle = d.ImageStyle
		}
		t.BadgeVocabulary, _ = h.vocabularyName(d.BadgeVocabularyID)
		h.searchTypes[d.NodeType] = d
		h.file.SearchTypes = append(h.file.SearchTypes, t)
	}
	settings, err := s.searchConfig.SearchSettings(ctx)
	if err != nil {
		return err
	}
	h.file.Search = &Search{PlaceholderImage: settings.PlaceholderImage}
	if _, ok := h.menus[settings.CategoriesMenu]; ok {
		h.file.Search.CategoriesMenu = settings.CategoriesMenu
	}
	h.leaveFiles(SectionSearch, searchName, settings.PlaceholderImage)
	return nil
}

func (c *comparison) checkSearchType(p *Messages, v *SearchType) {
	if !c.hasPages(v.ContentType) {
		p.add(i18n.Errorf("no content type \"@name\"", "@name", v.ContentType))
		return
	}
	if v.Limit < 0 {
		p.add(i18n.Errorf("limit: not negative"))
	}
	field := func(key, name string, want entity.ContentTypeFieldType) {
		if name == "" {
			return
		}
		if t, _ := c.fieldType(name); t != want || !c.available(KindTypeField, typeFieldName(v.ContentType, name)) {
			p.add(i18n.Errorf("@key: the type has no @type field \"@name\"", "@key", key, "@type", want, "@name", name))
		}
	}
	for _, name := range v.MatchFields {
		field("match_fields", name, entity.FieldTypeText)
	}
	field("title_field", v.TitleField, entity.FieldTypeText)
	field("subtitle_field", v.SubtitleField, entity.FieldTypeText)
	field("image_field", v.ImageField, entity.FieldTypeImage)
	if v.BadgeVocabulary != "" && !c.available(KindVocabulary, v.BadgeVocabulary) {
		p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", v.BadgeVocabulary))
	}
}

func (c *comparison) checkSearch(p *Messages, v *Search) {
	if v.CategoriesMenu != "" && !c.available(KindMenu, v.CategoriesMenu) {
		p.add(i18n.Errorf("no menu \"@name\"", "@name", v.CategoriesMenu))
	}
}

// searchWarnings - what to know before saving how the search takes a type
// over was (nil - as it takes a type that isn't listed).
func (c *comparison) searchWarnings(was, v *SearchType) Messages {
	var out Messages
	if !v.Enabled && (was == nil || was.Enabled) {
		out.add(i18n.Errorf("the search no longer finds content of the type"))
	}
	if v.ImageStyle != "" && !c.available(KindImageStyle, v.ImageStyle) {
		out.add(i18n.Errorf("no image style \"@name\" here", "@name", v.ImageStyle))
	}
	return out
}

func (w *writer) saveSearchType(ctx context.Context, e entry) error {
	v := e.value.(*SearchType)
	err := w.site.search.SaveType(ctx, entity.SearchTypeDef{
		NodeType: v.ContentType, Weight: v.Weight, Limit: v.Limit, Label: v.Label, AllFields: v.AllFields,
		MatchFields: slices.Clone(v.MatchFields), TitleField: v.TitleField, SubtitleField: v.SubtitleField,
		ImageField: v.ImageField, ImageStyle: v.ImageStyle, BadgeVocabularyID: w.here.vocabularies[v.BadgeVocabulary].ID,
	}, false)
	if err != nil || v.Enabled {
		return err
	}
	// Saved as one the search takes: taken out, its settings stay.
	return w.site.search.RemoveType(ctx, v.ContentType)
}

func (w *writer) saveSearch(ctx context.Context, e entry) error {
	v := e.value.(*Search)
	return w.site.search.SaveSettings(ctx, entity.SearchSettings{PlaceholderImage: v.PlaceholderImage, CategoriesMenu: v.CategoriesMenu})
}
