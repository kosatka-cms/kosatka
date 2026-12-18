// Package transfer - a site's settings moved to another Kosatka site: the
// settings written as a file (Site.Read, File.Write), the file compared
// with the other site (Site.Compare) and applied there (Site.Apply).
//
// The file names everything by its machine name, never by an ID: the IDs of
// two sites differ. It has only what its types below list - no passwords
// and keys, no accounts, no content, nothing of the site's own (address,
// name, mail). What a file doesn't name is empty or off.
//
// Applying adds and updates, never deletes: what only the other site has is
// told and stays. It is one transaction - all of it or nothing. What can't
// be applied (a field of another type, a vocabulary neither the site nor
// the file has…) is refused by name with what depends on it; the rest goes.
package transfer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

const (
	// Format - what File.Format says: the file is a site's settings.
	Format = "kosatka-settings"
	// Version - the version of the format this engine writes, and the
	// latest it reads.
	Version = 1
	// MaxSize - the largest file Parse takes, in bytes.
	MaxSize = 16 << 20
)

// The file's sections, in the order they are applied: what a setting
// refers to comes before it.
const (
	SectionDateFormats = "date_formats"
	SectionImageStyles = "image_styles"
	SectionTextFormats = "text_formats"
	// SectionRoles - applied only when it is named (Options.Sections).
	SectionRoles         = "roles"
	SectionProfileFields = "profile_fields"
	SectionVocabularies  = "vocabularies"
	SectionContentTypes  = "content_types"
	SectionViews         = "views"
	SectionMenus         = "menus"
	SectionBlocks        = "blocks"
	SectionFrontPage     = "front_page"
	SectionSEO           = "seo"
	SectionBreadcrumbs   = "breadcrumbs"
	SectionSearch        = "search"
)

// Sections - every section, in their order.
func Sections() []string {
	return []string{
		SectionDateFormats, SectionImageStyles, SectionTextFormats, SectionRoles, SectionProfileFields,
		SectionVocabularies, SectionContentTypes, SectionViews, SectionMenus, SectionBlocks, SectionFrontPage,
		SectionSEO, SectionBreadcrumbs, SectionSearch,
	}
}

// sectionLabels - the sections for people.
var sectionLabels = map[string]string{
	SectionDateFormats:   i18n.N("Date formats"),
	SectionImageStyles:   i18n.N("Image styles"),
	SectionTextFormats:   i18n.N("Text formats"),
	SectionRoles:         i18n.N("Roles and permissions"),
	SectionProfileFields: i18n.N("User fields"),
	SectionVocabularies:  i18n.N("Vocabularies and terms"),
	SectionContentTypes:  i18n.N("Content types and fields"),
	SectionViews:         i18n.N("Views (lists)"),
	SectionMenus:         i18n.N("Menus"),
	SectionBlocks:        i18n.N("Blocks"),
	SectionFrontPage:     i18n.N("Front page"),
	SectionSEO:           "SEO",
	SectionBreadcrumbs:   i18n.N("Breadcrumbs"),
	SectionSearch:        i18n.N("Search"),
}

// SectionLabel - the section in the request's language.
func SectionLabel(ctx context.Context, section string) string {
	if label := sectionLabels[section]; label != "" {
		return i18n.T(ctx, label)
	}
	return section
}

// File - a site's settings. Sections - those it has: one it has empty tells
// that the site has none, one it doesn't have tells nothing.
type File struct {
	Format  string `yaml:"format"`
	Version int    `yaml:"version"`
	// Engine - the engine's version that wrote the file, Modules - the
	// modules on there: for the reader, nothing is done by them.
	Engine   string   `yaml:"engine,omitempty"`
	Modules  []string `yaml:"modules,omitempty"`
	Sections []string `yaml:"sections"`
	// LeftOut - what of these settings the file couldn't take.
	LeftOut []LeftOut `yaml:"left_out,omitempty"`

	DateFormats []DateFormat `yaml:"date_formats,omitempty"`
	ImageStyles []ImageStyle `yaml:"image_styles,omitempty"`
	TextFormats []TextFormat `yaml:"text_formats,omitempty"`
	// Permissions - every permission there is on the site, granted to a
	// role or not: what the roles are told among (Role).
	Permissions     []string         `yaml:"permissions,omitempty"`
	Roles           []Role           `yaml:"roles,omitempty"`
	ProfileFields   []ProfileField   `yaml:"profile_fields,omitempty"`
	Vocabularies    []Vocabulary     `yaml:"vocabularies,omitempty"`
	Fields          []Field          `yaml:"fields,omitempty"`
	ContentTypes    []ContentType    `yaml:"content_types,omitempty"`
	Views           []View           `yaml:"views,omitempty"`
	ViewDisplays    []ViewDisplay    `yaml:"view_displays,omitempty"`
	Menus           []Menu           `yaml:"menus,omitempty"`
	Blocks          []Block          `yaml:"blocks,omitempty"`
	BlockPlacements []BlockPlacement `yaml:"block_placements,omitempty"`
	FrontPage       *FrontPage       `yaml:"front_page,omitempty"`
	SEOTemplates    []SEOTemplate    `yaml:"seo_templates,omitempty"`
	SEORules        []SEORule        `yaml:"seo_rules,omitempty"`
	Breadcrumbs     []BreadcrumbRule `yaml:"breadcrumbs,omitempty"`
	SearchTypes     []SearchType     `yaml:"search_types,omitempty"`
	Search          *Search          `yaml:"search,omitempty"`
}

// LeftOut - a setting the file doesn't have: of which section, of what (a
// name as the comparison shows it) and which (a setting's key, or why - an
// interface string).
type LeftOut struct {
	Section string `yaml:"section"`
	Name    string `yaml:"name"`
	Setting string `yaml:"setting"`
	// Values - what it is about: the files, the filter.
	Values []string `yaml:"values,omitempty"`
}

// Text - which setting it is and what it is about, in the request's
// language.
func (l LeftOut) Text(ctx context.Context) string {
	out := i18n.T(ctx, l.Setting)
	if len(l.Values) > 0 {
		out += ": " + strings.Join(l.Values, ", ")
	}
	return out
}

// FrontPage - what the front page lists: the View's display named View
// ("" - nothing).
type FrontPage struct {
	View string `yaml:"view"`
}

// DateFormat - a date format (entity.DateFormat).
type DateFormat struct {
	Name    string `yaml:"name"`
	Label   string `yaml:"label"`
	Pattern string `yaml:"pattern"`
}

// ImageStyle - an image style (entity.ImageStyleDef).
type ImageStyle struct {
	Name        string `yaml:"name"`
	Label       string `yaml:"label"`
	Description string `yaml:"description,omitempty"`
	Width       int    `yaml:"width"`
	Height      int    `yaml:"height,omitempty"`
	Mode        string `yaml:"mode"`
	Anchor      string `yaml:"anchor"`
	Quality     int    `yaml:"quality"`
	Format      string `yaml:"format"`
	HiDPI       bool   `yaml:"hidpi,omitempty"`
}

// TextFormat - a text format (entity.TextFormatDef). MaxFileSize - in
// bytes.
type TextFormat struct {
	Name        string `yaml:"name"`
	Label       string `yaml:"label"`
	Enabled     bool   `yaml:"enabled,omitempty"`
	Weight      int    `yaml:"weight,omitempty"`
	AllowedTags string `yaml:"allowed_tags,omitempty"`
	AllowClass  bool   `yaml:"allow_class,omitempty"`
	RichEditor  bool   `yaml:"rich_editor,omitempty"`
	Plugins     string `yaml:"plugins,omitempty"`
	Toolbar     string `yaml:"toolbar,omitempty"`
	// HiddenHeadings - the headings the editor's menu leaves out
	// (entity.TextFormatDef.EditorHiddenHeadings): "h1", "h1 h5 h6".
	HiddenHeadings    string   `yaml:"hidden_headings,omitempty"`
	AllowedExtensions []string `yaml:"allowed_extensions,omitempty"`
	MaxFileSize       int      `yaml:"max_file_size,omitempty"`
	Filters           []string `yaml:"filters,omitempty"`
}

// Vocabulary - a vocabulary (entity.TaxonomyVocabulary; Name - its Slug).
// Terms - its terms, parents before children; nil - not in the file.
type Vocabulary struct {
	Name        string `yaml:"name"`
	Label       string `yaml:"label"`
	Description string `yaml:"description,omitempty"`
	Path        string `yaml:"path,omitempty"`
	TermPages   bool   `yaml:"term_pages,omitempty"`
	Weight      int    `yaml:"weight,omitempty"`
	Terms       []Term `yaml:"terms,omitempty"`
}

// Term - a term (entity.TaxonomyTerm); Parent - its parent's slug;
// Fields - its values of its vocabulary's fields of the types a file
// holds (termValueTypes) by field name, as plain data
// (entity.FieldValuesData).
type Term struct {
	Slug        string         `yaml:"slug"`
	Name        string         `yaml:"name"`
	Description string         `yaml:"description,omitempty"`
	PageTitle   string         `yaml:"page_title,omitempty"`
	Parent      string         `yaml:"parent,omitempty"`
	Weight      int            `yaml:"weight,omitempty"`
	Fields      map[string]any `yaml:"fields,omitempty"`
}

// Field - a field the content types share (entity.FieldStorageDef);
// Settings - storageSettings.
type Field struct {
	Name     string                      `yaml:"name"`
	Type     entity.ContentTypeFieldType `yaml:"type"`
	Settings map[string]any              `yaml:"settings,omitempty"`
}

// ContentType - a content type, or a field set (entity.ContentTypeDef);
// Vocabulary - a vocabulary's field set's (FieldSet too): the vocabulary
// whose terms have its fields.
type ContentType struct {
	Name              string                `yaml:"name"`
	Label             string                `yaml:"label"`
	Description       string                `yaml:"description,omitempty"`
	FieldSet          bool                  `yaml:"field_set,omitempty"`
	Vocabulary        string                `yaml:"vocabulary,omitempty"`
	Enabled           bool                  `yaml:"enabled,omitempty"`
	Path              string                `yaml:"path,omitempty"`
	Publishing        entity.NodePublishing `yaml:"publishing,omitempty"`
	Promote           bool                  `yaml:"promote,omitempty"`
	Sticky            bool                  `yaml:"sticky,omitempty"`
	Comments          entity.CommentMode    `yaml:"comments,omitempty"`
	HideEmptyComments bool                  `yaml:"hide_empty_comments,omitempty"`
	RedirectField     string                `yaml:"redirect_field,omitempty"`
	ShowSubmitted     bool                  `yaml:"show_submitted,omitempty"`
	ShowViewCount     bool                  `yaml:"show_view_count,omitempty"`
	ShowTOC           bool                  `yaml:"show_toc,omitempty"`
	Revisions         bool                  `yaml:"revisions,omitempty"`
	RevisionsKeep     int                   `yaml:"revisions_keep,omitempty"`
	Preview           bool                  `yaml:"preview,omitempty"`
	ViewRoles         []string              `yaml:"view_roles,omitempty"`
	Fields            []TypeField           `yaml:"fields,omitempty"`
}

// TypeField - a field on a content type (entity.FieldInstanceDef): Field -
// its name; FormGroup, PageGroup - the group field it is in on the form and
// on the page; GroupInForm, GroupOnPage - a group's own places; Settings -
// instanceSettings.
type TypeField struct {
	Field            string             `yaml:"field"`
	Label            string             `yaml:"label"`
	Required         bool               `yaml:"required,omitempty"`
	HiddenInForm     bool               `yaml:"hidden_in_form,omitempty"`
	SortOrder        int                `yaml:"sort_order,omitempty"`
	FormGroup        string             `yaml:"form_group,omitempty"`
	ShowOnDetail     bool               `yaml:"show_on_detail,omitempty"`
	ShowLabel        bool               `yaml:"show_label,omitempty"`
	RendersInBody    bool               `yaml:"renders_in_body,omitempty"`
	DisplayOrder     int                `yaml:"display_order,omitempty"`
	PageGroup        string             `yaml:"page_group,omitempty"`
	DetailImageStyle string             `yaml:"detail_image_style,omitempty"`
	ListImageStyle   string             `yaml:"list_image_style,omitempty"`
	Formatter        string             `yaml:"formatter,omitempty"`
	Layout           entity.FieldLayout `yaml:"layout,omitempty"`
	DateFormat       string             `yaml:"date_format,omitempty"`
	GroupInForm      bool               `yaml:"group_in_form,omitempty"`
	GroupOnPage      bool               `yaml:"group_on_page,omitempty"`
	Settings         map[string]any     `yaml:"settings,omitempty"`
}

// fileHeader - the comment a written file starts with.
const fileHeader = `# The settings of a Kosatka site. To see what they would change on another:
#   app settings import <this file>
`

// Write writes the file to w as YAML.
func (f *File) Write(w io.Writer) error {
	if _, err := io.WriteString(w, fileHeader); err != nil {
		return err
	}
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return err
	}
	return enc.Close()
}

// Parse reads a file Write wrote: its keys known, its names there and used
// once; the values are checked by the comparison, setting by setting.
func Parse(data []byte) (*File, error) {
	if len(data) > MaxSize {
		return nil, i18n.Errorf("the file is larger than @size MB", "@size", MaxSize>>20)
	}
	// The header first: a later version's file has keys unknown here.
	var head struct {
		Format  string `yaml:"format"`
		Version int    `yaml:"version"`
		Engine  string `yaml:"engine"`
	}
	// YAML, but of something else: not a list of keys.
	var other *yaml.TypeError
	err := yaml.Unmarshal(data, &head)
	if err != nil && !errors.As(err, &other) {
		return nil, i18n.Errorf("the file can't be read: @error", "@error", err)
	}
	if err != nil || head.Format != Format {
		return nil, i18n.Errorf("not a file of a Kosatka site's settings")
	}
	if head.Version < 1 || head.Version > Version {
		return nil, i18n.Errorf("the file's format is version @version (engine @engine), this engine reads up to @latest: update the engine",
			"@version", head.Version, "@engine", head.Engine, "@latest", Version)
	}
	f := &File{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(f); err != nil {
		return nil, i18n.Errorf("the file can't be read: @error", "@error", err)
	}
	f.normalize()
	return f, f.check()
}

// oldComponentsField - a components field as an engine before 0.3.0
// wrote it, type "blocks" and the setting block_types, made one of now.
func oldComponentsField(fl *Field) {
	if fl.Type == "blocks" {
		fl.Type = entity.FieldTypeComponents
	}
	sets, ok := fl.Settings["block_types"]
	if !ok || fl.Type != entity.FieldTypeComponents {
		return
	}
	delete(fl.Settings, "block_types")
	if _, set := fl.Settings["component_types"]; !set {
		fl.Settings["component_types"] = sets
	}
}

// clone - the file again, to change it.
func (f *File) clone() (*File, error) {
	data, err := yaml.Marshal(f)
	if err != nil {
		return nil, err
	}
	out := &File{}
	if err := yaml.Unmarshal(data, out); err != nil {
		return nil, err
	}
	out.normalize()
	return out, nil
}

// normalize brings the texts to the form the site keeps them in, as its
// admin does on saving, so a comparison sees no difference in what is the
// same; and gives names to the things that have none (nameThings).
func (f *File) normalize() {
	for i := range f.DateFormats {
		d := &f.DateFormats[i]
		trim(&d.Name, &d.Label, &d.Pattern)
	}
	for i := range f.ImageStyles {
		s := &f.ImageStyles[i]
		trim(&s.Name, &s.Label, &s.Description)
	}
	for i := range f.TextFormats {
		t := &f.TextFormats[i]
		trim(&t.Name, &t.Label, &t.AllowedTags, &t.Plugins, &t.Toolbar)
		t.HiddenHeadings = strings.Join(strings.Fields(strings.ToLower(t.HiddenHeadings)), " ")
	}
	f.normalizeRoles()
	for i := range f.ProfileFields {
		trim(&f.ProfileFields[i].Name, &f.ProfileFields[i].Label)
	}
	for i := range f.Vocabularies {
		v := &f.Vocabularies[i]
		trim(&v.Name, &v.Label, &v.Description)
		v.Path = service.NormalizeTermPathPrefix(v.Path)
		for j := range v.Terms {
			t := &v.Terms[j]
			// The description is output unescaped on the term's page.
			t.Description = htmlsanitize.SanitizeAdmin(t.Description)
			trim(&t.Slug, &t.Name, &t.Description, &t.PageTitle, &t.Parent)
		}
	}
	for i := range f.Fields {
		trim(&f.Fields[i].Name)
		oldComponentsField(&f.Fields[i])
		canonSettings(f.Fields[i].Settings)
	}
	for i := range f.ContentTypes {
		t := &f.ContentTypes[i]
		trim(&t.Name, &t.Label, &t.Description, &t.Path, &t.RedirectField)
		slices.Sort(t.ViewRoles)
		for j := range t.Fields {
			trim(&t.Fields[j].Field, &t.Fields[j].Label)
			canonSettings(t.Fields[j].Settings)
		}
	}
	f.normalizeViews()
	for i := range f.Menus {
		m := &f.Menus[i]
		trim(&m.Name, &m.Label, &m.Description)
		for _, l := range m.allLinks() {
			trim(&l.Title, &l.URL, &l.Content, &l.View)
		}
	}
	for i := range f.Blocks {
		b := &f.Blocks[i]
		trim(&b.Name, &b.Title, &b.TextFormat)
	}
	for i := range f.BlockPlacements {
		p := &f.BlockPlacements[i]
		trim(&p.Theme, &p.Region, &p.Block, &p.Plugin, &p.View, &p.Menu, &p.Title, &p.Pages)
		if p.Scope != entity.BlockVisibilityContentType {
			p.ContentTypes = nil
		}
		if p.Scope != entity.BlockVisibilityPages {
			p.Pages, p.PagesMode = "", ""
		}
		slices.Sort(p.ContentTypes)
		slices.Sort(p.Roles)
	}
	for i := range f.SEOTemplates {
		f.SEOTemplates[i].normalize()
	}
	for _, r := range append(f.seoRules(), f.breadcrumbRules()...) {
		r.normalize()
	}
	for i := range f.SEORules {
		trim(&f.SEORules[i].Title, &f.SEORules[i].Description)
	}
	for i := range f.Breadcrumbs {
		trim(&f.Breadcrumbs[i].Link)
	}
	for i := range f.SearchTypes {
		t := &f.SearchTypes[i]
		trim(&t.ContentType, &t.Label)
	}
	if f.Search != nil {
		trim(&f.Search.PlaceholderImage, &f.Search.CategoriesMenu)
	}
	f.nameThings()
}

// nameThings names the menus' links, the blocks' placements and the rules:
// they have no names of their own.
func (f *File) nameThings() {
	for i := range f.Menus {
		f.Menus[i].nameLinks()
	}
	namePlacements(f.BlockPlacements)
	nameRules(f.seoRules())
	nameRules(f.breadcrumbRules())
}

// trim - the texts without the spaces around them.
func trim(list ...*string) {
	for _, s := range list {
		*s = strings.TrimSpace(*s)
	}
}

// check reports unknown sections, things without a name and names used
// twice.
func (f *File) check() error {
	var errs Messages
	for _, s := range f.Sections {
		if !slices.Contains(Sections(), s) {
			errs.add(i18n.Errorf("unknown section \"@name\"", "@name", s))
		}
	}
	seen := map[entryKey]bool{}
	for _, e := range f.entries() {
		switch {
		case e.name == "":
			errs.add(i18n.Errorf("@kind: one without a name", "@kind", e.kind.label()))
		case seen[e.entryKey]:
			errs.add(i18n.Errorf("@kind: \"@name\" is there twice", "@kind", e.kind.label(), "@name", e.name))
		}
		seen[e.entryKey] = true
	}
	// A View of several displays has another name on every site: without it
	// in the file there is no telling which one it is.
	for _, d := range f.ViewDisplays {
		if d.View != "" && !seen[entryKey{KindView, d.View}] {
			errs.add(i18n.Errorf("the view display @name: views has no \"@view\"", "@name", d.Name, "@view", d.View))
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// OwnSections - the sections the file has, if empty, in their order.
func (f *File) OwnSections() []string {
	return slices.DeleteFunc(Sections(), func(s string) bool { return !f.has(s) })
}

// has reports whether the file has the section, if empty.
func (f *File) has(section string) bool {
	if slices.Contains(f.Sections, section) {
		return true
	}
	return slices.ContainsFunc(f.entries(), func(e entry) bool { return e.kind.section() == section })
}
