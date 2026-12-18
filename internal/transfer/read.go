package transfer

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/buildinfo"
	"github.com/kosatka-cms/kosatka/internal/domain/accounts"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database/viewquery"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Site - the site whose settings are read and written, through the services
// its admin uses.
type Site struct {
	uow          entity.UnitOfWork
	contentTypes service.ContentTypeService
	textFormats  service.TextFormatService
	imageStyles  service.ImageStyleService
	dateFormats  *service.DateFormatService
	taxonomy     service.TaxonomyService
	permissions  *service.PermissionService
	roles        entity.RoleRepository
	profile      *accounts.UserFieldService
	views        views.Service
	menus        service.MenuService
	blocks       service.BlockService
	seo          *service.SEOService
	breadcrumbs  *service.BreadcrumbService
	search       *service.SearchService
	siteInfo     *database.SiteInformationRepository
	nodes        *database.NodeRepository
	termRecords  entity.TermRecordRepository
	users        entity.UserRepository
	// viewRows, placements, searchConfig - the repositories, for what the
	// services don't do.
	viewRows     entity.ViewRepository
	placements   entity.BlockRepository
	searchConfig entity.SearchConfigRepository
	client       *generated.Client
}

// New - the site on its database: db and the ent client over it. Its
// services are its own: a running site learns of what they write by a
// restart.
func New(db *sql.DB, client *generated.Client, logger *slog.Logger) *Site {
	uow := database.NewUnitOfWork(client)
	viewRows, placements := database.NewViewRepository(client), database.NewBlockRepository(client)
	nodes, fields := database.NewNodeRepository(client), database.NewContentTypeRepository(client)
	profileFields, searchConfig, seo := database.NewUserFieldRepository(db), database.NewSearchConfigRepository(db), database.NewSEORepository(db)
	s := &Site{
		uow:          uow,
		contentTypes: service.NewContentTypeService(fields, nodes, uow, logger),
		textFormats:  service.NewTextFormatService(database.NewTextFormatRepository(client), logger),
		imageStyles:  service.NewImageStyleService(database.NewImageStyleRepository(client), logger),
		dateFormats:  service.NewDateFormatService(database.NewDateFormatRepository(db), logger),
		taxonomy:     service.NewTaxonomyService(database.NewTaxonomyRepository(client), logger),
		roles:        database.NewRoleRepository(client.Role),
		profile:      accounts.NewUserFieldService(profileFields),
		menus:        service.NewMenuService(database.NewMenuRepository(client), nodes, database.NewTaxonomyRepository(client), viewRows, uow, logger),
		blocks:       service.NewBlockService(placements, uow, logger),
		siteInfo:     database.NewSiteInformationRepository(db),
		nodes:        nodes,
		termRecords:  database.NewTermRecordRepository(client),
		users:        database.NewUserRepository(client.User, profileFields),
		viewRows:     viewRows,
		placements:   placements,
		searchConfig: searchConfig,
		client:       client,
	}
	s.permissions = service.NewPermissionService(s.roles, fields, s.textFormats, logger)
	// Of these three only the settings are used here, no page is made.
	s.seo = service.NewSEOService(seo, seo, s.taxonomy, nil, logger)
	s.breadcrumbs = service.NewBreadcrumbService(nil, database.NewBreadcrumbRuleRepository(client), nil, s.taxonomy, fields, logger)
	s.search = service.NewSearchService(nil, searchConfig, nil, logger)
	s.views = views.NewService(viewRows, viewquery.New(client), fields, uow, s.pathOwner, logger)
	return s
}

// ReadOptions - what Read writes to the file: Sections (none - every one);
// Terms - the vocabularies whose terms go too (AllTerms - every one's).
type ReadOptions struct {
	Sections []string
	Terms    []string
	AllTerms bool
}

// Read - the site's settings as a file.
func (s *Site) Read(ctx context.Context, opts ReadOptions) (*File, error) {
	if err := checkSections(opts.Sections); err != nil {
		return nil, err
	}
	h, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	for _, name := range opts.Terms {
		if _, ok := h.vocabularies[name]; !ok {
			return nil, fmt.Errorf("no vocabulary %q (the site has: %s)", name, strings.Join(sortedKeys(h.vocabularies), ", "))
		}
	}
	f := h.file
	f.dropLostLinks()
	f.keepSections(opts.Sections)
	for i := range f.Vocabularies {
		if name := f.Vocabularies[i].Name; !opts.AllTerms && !slices.Contains(opts.Terms, name) {
			f.Vocabularies[i].Terms = nil
			f.LeftOut = slices.DeleteFunc(f.LeftOut, func(l LeftOut) bool {
				return l.Section == SectionVocabularies && strings.HasPrefix(l.Name, termName(name, ""))
			})
		}
	}
	if len(f.LeftOut) == 0 {
		f.LeftOut = nil
	}
	return f, nil
}

// checkSections reports names that are no sections'.
func checkSections(names []string) error {
	for _, n := range names {
		if !slices.Contains(Sections(), n) {
			return fmt.Errorf("no section %q (there are: %s)", n, strings.Join(Sections(), ", "))
		}
	}
	return nil
}

// keepSections leaves only the sections named in the file; none named - all
// it has.
func (f *File) keepSections(names []string) {
	if len(names) == 0 {
		return
	}
	var kept []string
	for _, s := range Sections() {
		if slices.Contains(names, s) && f.has(s) {
			kept = append(kept, s)
		}
	}
	drop := func(s string) bool { return !slices.Contains(kept, s) }
	if drop(SectionDateFormats) {
		f.DateFormats = nil
	}
	if drop(SectionImageStyles) {
		f.ImageStyles = nil
	}
	if drop(SectionTextFormats) {
		f.TextFormats = nil
	}
	if drop(SectionRoles) {
		f.Roles, f.Permissions = nil, nil
	}
	if drop(SectionProfileFields) {
		f.ProfileFields = nil
	}
	if drop(SectionVocabularies) {
		f.Vocabularies = nil
	}
	if drop(SectionContentTypes) {
		f.ContentTypes, f.Fields = nil, nil
	}
	if drop(SectionViews) {
		f.Views, f.ViewDisplays = nil, nil
	}
	if drop(SectionMenus) {
		f.Menus = nil
	}
	if drop(SectionBlocks) {
		f.Blocks, f.BlockPlacements = nil, nil
	}
	if drop(SectionFrontPage) {
		f.FrontPage = nil
	}
	if drop(SectionSEO) {
		f.SEOTemplates, f.SEORules = nil, nil
	}
	if drop(SectionBreadcrumbs) {
		f.Breadcrumbs = nil
	}
	if drop(SectionSearch) {
		f.SearchTypes, f.Search = nil, nil
	}
	f.LeftOut = slices.DeleteFunc(slices.Clone(f.LeftOut), func(l LeftOut) bool { return drop(l.Section) })
	if len(f.LeftOut) == 0 {
		f.LeftOut = nil
	}
	f.Sections = kept
}

// snapshot - the site's settings as they are: as a file, and the records by
// the file's names.
type snapshot struct {
	file *File

	dateFormats  map[string]entity.DateFormat
	imageStyles  map[string]entity.ImageStyleDef
	textFormats  map[string]entity.TextFormatDef
	vocabularies map[string]entity.TaxonomyVocabulary
	// terms, typeFields - by termName, typeFieldName.
	terms         map[string]entity.TaxonomyTerm
	types         map[string]entity.ContentTypeDef
	storages      map[string]entity.FieldStorageDef
	typeFields    map[string]entity.FieldInstanceDef
	roles         map[string]entity.Role
	profileFields map[string]entity.UserFieldDef
	// views - the Default displays by their View's name, displays - the
	// others.
	views    map[string]entity.ViewDisplayDef
	displays map[string]entity.ViewDisplayDef
	menus    map[string]entity.MenuDef
	// links, placements - by MenuLink.key, BlockPlacement.key.
	links      map[string]entity.MenuLinkDef
	blocks     map[string]entity.BlockDef
	placements map[string]entity.BlockPlacementDef
	// seoRules, breadcrumbs - by RuleContent.key.
	seoRules    map[string]entity.SEORuleDef
	breadcrumbs map[string]entity.BreadcrumbRuleDef
	searchTypes map[string]entity.SearchTypeDef
	// theme - the key of the site's theme.
	theme string
	// storageNames, termRefs - the fields and terms by ID.
	storageNames map[int]string
	termRefs     map[int]TermRef
}

// snapshot reads the site.
func (s *Site) snapshot(ctx context.Context) (*snapshot, error) {
	h := &snapshot{
		file:          &File{Format: Format, Version: Version, Engine: buildinfo.Get().Version, Sections: Sections()},
		dateFormats:   map[string]entity.DateFormat{},
		imageStyles:   map[string]entity.ImageStyleDef{},
		textFormats:   map[string]entity.TextFormatDef{},
		vocabularies:  map[string]entity.TaxonomyVocabulary{},
		terms:         map[string]entity.TaxonomyTerm{},
		types:         map[string]entity.ContentTypeDef{},
		storages:      map[string]entity.FieldStorageDef{},
		typeFields:    map[string]entity.FieldInstanceDef{},
		roles:         map[string]entity.Role{},
		profileFields: map[string]entity.UserFieldDef{},
		views:         map[string]entity.ViewDisplayDef{},
		displays:      map[string]entity.ViewDisplayDef{},
		menus:         map[string]entity.MenuDef{},
		links:         map[string]entity.MenuLinkDef{},
		blocks:        map[string]entity.BlockDef{},
		placements:    map[string]entity.BlockPlacementDef{},
		seoRules:      map[string]entity.SEORuleDef{},
		breadcrumbs:   map[string]entity.BreadcrumbRuleDef{},
		searchTypes:   map[string]entity.SearchTypeDef{},
	}
	for _, m := range entity.Modules {
		if service.ModuleEnabled(m.Name) {
			h.file.Modules = append(h.file.Modules, m.Name)
		}
	}
	slices.Sort(h.file.Modules)
	for _, read := range []func(context.Context, *snapshot) error{
		s.readDateFormats, s.readImageStyles, s.readTextFormats, s.readRoles, s.readProfileFields, s.readVocabularies, s.readContentTypes,
		s.readViews, s.readMenus, s.readBlocks, s.readFrontPage, s.readSEOTemplates, s.readSEORules, s.readBreadcrumbs, s.readSearch,
	} {
		if err := read(ctx, h); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func (s *Site) readDateFormats(ctx context.Context, h *snapshot) error {
	list, err := s.dateFormats.DateFormats(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.dateFormats[d.MachineName] = d
		h.file.DateFormats = append(h.file.DateFormats, DateFormat{Name: d.MachineName, Label: d.Label, Pattern: d.Pattern})
	}
	slices.SortFunc(h.file.DateFormats, func(a, b DateFormat) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func (s *Site) readImageStyles(ctx context.Context, h *snapshot) error {
	list, err := s.imageStyles.ImageStyles(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.imageStyles[d.Name] = d
		h.file.ImageStyles = append(h.file.ImageStyles, ImageStyle{
			Name: d.Name, Label: d.Label, Description: d.Description, Width: d.Width, Height: d.Height,
			Mode: d.Mode, Anchor: d.Anchor, Quality: d.Quality, Format: d.Format, HiDPI: d.HiDPI,
		})
	}
	slices.SortFunc(h.file.ImageStyles, func(a, b ImageStyle) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func (s *Site) readTextFormats(ctx context.Context, h *snapshot) error {
	list, err := s.textFormats.TextFormats(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.textFormats[d.MachineName] = d
		h.file.TextFormats = append(h.file.TextFormats, TextFormat{
			Name: d.MachineName, Label: d.Label, Enabled: d.Status == 1, Weight: d.Weight,
			AllowedTags: d.AllowedTags, AllowClass: d.AllowClassAttribute, RichEditor: d.HasRichEditor,
			Plugins: d.TinyMCEPlugins, Toolbar: d.TinyMCEToolbar, HiddenHeadings: d.EditorHiddenHeadings,
			AllowedExtensions: d.AllowedExtensionsList(), MaxFileSize: d.MaxFileSizeBytes, Filters: d.FilterNames(),
		})
	}
	slices.SortFunc(h.file.TextFormats, func(a, b TextFormat) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func (s *Site) readVocabularies(ctx context.Context, h *snapshot) error {
	list, err := s.taxonomy.Vocabularies(ctx)
	if err != nil {
		return err
	}
	sets, err := s.contentTypes.VocabularyFieldSets(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.vocabularies[d.Slug] = d
		v := Vocabulary{Name: d.Slug, Label: d.Name, Description: d.Desc, Path: d.TermPathPrefix, TermPages: d.PublicTermPages, Weight: d.Weight}
		terms, err := s.taxonomy.TermsByVocabularyID(ctx, d.ID)
		if err != nil {
			return err
		}
		slugs := make(map[int]string, len(terms))
		for _, t := range terms {
			h.terms[termName(d.Slug, t.Slug)] = t
			slugs[t.ID] = t.Slug
		}
		values := map[int]map[string]any{}
		if set, ok := sets[d.ID]; ok {
			if values, err = s.termValues(ctx, h, d, set, terms); err != nil {
				return err
			}
		}
		for _, t := range terms {
			v.Terms = append(v.Terms, Term{Slug: t.Slug, Name: t.Name, Description: t.Desc, PageTitle: t.PageTitle, Parent: slugs[t.ParentID], Weight: t.Weight,
				Fields: values[t.ID]})
		}
		slices.SortStableFunc(v.Terms, func(a, b Term) int {
			if a.Weight != b.Weight {
				return a.Weight - b.Weight
			}
			return strings.Compare(a.Slug, b.Slug)
		})
		if sorted, ok := parentsFirst(v.Terms); ok {
			v.Terms = sorted
		}
		h.file.Vocabularies = append(h.file.Vocabularies, v)
	}
	slices.SortFunc(h.file.Vocabularies, func(a, b Vocabulary) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// termValueTypes - the field types whose values a file holds with its
// terms: an image's or a file's are brought apart, what the others name
// (terms, content, users, components) has other numbers on another site.
var termValueTypes = []entity.ContentTypeFieldType{
	entity.FieldTypeText, entity.FieldTypeNumber, entity.FieldTypeBool, entity.FieldTypeDate, entity.FieldTypeEmail,
	entity.FieldTypePhone, entity.FieldTypeList, entity.FieldTypeLink, entity.FieldTypeLocation,
}

// termValues - the values of the terms of vocabulary v (its field set
// set) a file holds (termValueTypes), by term ID; the others with values
// are noted as left out.
func (s *Site) termValues(ctx context.Context, h *snapshot, v entity.TaxonomyVocabulary, set entity.ContentTypeDef, terms entity.TaxonomyTerms) (map[int]map[string]any, error) {
	fields, err := s.contentTypes.FieldsByContentTypeID(ctx, set.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]int, len(terms))
	for i, t := range terms {
		ids[i] = t.ID
	}
	values, _, err := s.termRecords.Values(ctx, ids, fields)
	if err != nil {
		return nil, err
	}
	held := slices.DeleteFunc(slices.Clone(fields), func(f entity.FieldInstanceDef) bool { return !slices.Contains(termValueTypes, f.FieldType) })
	out := map[int]map[string]any{}
	for _, t := range terms {
		of := values[t.ID]
		if data := entity.FieldValuesData(held, of); len(data) > 0 {
			out[t.ID] = data
		}
		var files, others []string
		for _, f := range fields {
			if slices.Contains(termValueTypes, f.FieldType) || entity.FieldValuesEmpty(map[int]any{f.ID: of[f.ID]}) {
				continue
			}
			if f.FieldType == entity.FieldTypeImage || f.FieldType == entity.FieldTypeFile {
				files = append(files, f.MachineName)
			} else {
				others = append(others, f.MachineName)
			}
		}
		name := termName(v.Slug, t.Slug)
		if len(files) > 0 {
			h.leaveOut(SectionVocabularies, name, i18n.N("the files of its fields: bring them apart"), files...)
		}
		if len(others) > 0 {
			h.leaveOut(SectionVocabularies, name, i18n.N("its fields naming terms, content, users or components"), others...)
		}
	}
	return out, nil
}

// parentsFirst - terms with every parent among them before its children,
// otherwise in their order; false - they make a loop.
func parentsFirst(terms []Term) ([]Term, bool) {
	index := make(map[string]int, len(terms))
	for i, t := range terms {
		index[t.Slug] = i
	}
	out := make([]Term, 0, len(terms))
	// 1 - on the way up from a child, 2 - placed.
	state := make([]int, len(terms))
	var place func(i int) bool
	place = func(i int) bool {
		switch state[i] {
		case 1:
			return false
		case 2:
			return true
		}
		state[i] = 1
		if p, ok := index[terms[i].Parent]; ok && terms[i].Parent != "" && !place(p) {
			return false
		}
		state[i] = 2
		out = append(out, terms[i])
		return true
	}
	for i := range terms {
		if !place(i) {
			return nil, false
		}
	}
	return out, true
}

func (s *Site) readContentTypes(ctx context.Context, h *snapshot) error {
	types, err := s.contentTypes.ContentTypes(ctx)
	if err != nil {
		return err
	}
	sets, err := s.contentTypes.FieldSets(ctx)
	if err != nil {
		return err
	}
	// The vocabularies' sets too, each naming its vocabulary.
	vocabularySets, err := s.contentTypes.VocabularyFieldSets(ctx)
	if err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(vocabularySets)) {
		if _, known := h.vocabularyName(id); known {
			sets = append(sets, vocabularySets[id])
		}
	}
	for _, d := range append(slices.Clone(types), sets...) {
		h.types[d.MachineName] = d
		vocabulary, _ := h.vocabularyName(d.VocabularyID)
		t := ContentType{
			Name: d.MachineName, Label: d.Label, Description: d.Description, FieldSet: d.Embedded, Vocabulary: vocabulary, Enabled: d.Status == 1,
			Path: d.PathPattern, Publishing: d.DefaultPublishing, Promote: d.DefaultPromote, Sticky: d.DefaultSticky,
			Comments: d.DefaultCommentMode, HideEmptyComments: d.HideEmptyComments, RedirectField: d.RedirectField,
			ShowSubmitted: d.ShowSubmitted, ShowViewCount: d.ShowViewCount, ShowTOC: d.ShowTOC, Revisions: d.Revisions, RevisionsKeep: d.RevisionsKeep,
			Preview: !d.NoPreview, ViewRoles: slices.Sorted(slices.Values(d.ViewRoles)),
		}
		fields, err := s.contentTypes.FieldsByContentTypeID(ctx, d.ID)
		if err != nil {
			return err
		}
		names := make(map[int]string, len(fields))
		for _, f := range fields {
			names[f.ID] = f.MachineName
		}
		for _, f := range fields {
			h.readField(d.MachineName, f)
			t.Fields = append(t.Fields, h.typeField(d.MachineName, f, names))
		}
		slices.SortStableFunc(t.Fields, func(a, b TypeField) int {
			if a.SortOrder != b.SortOrder {
				return a.SortOrder - b.SortOrder
			}
			return strings.Compare(a.Field, b.Field)
		})
		h.file.ContentTypes = append(h.file.ContentTypes, t)
	}
	slices.SortFunc(h.file.ContentTypes, func(a, b ContentType) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(h.file.Fields, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// readField adds the field f of a content type to the snapshot, and what
// its types share - once.
func (h *snapshot) readField(typ string, f entity.FieldInstanceDef) {
	h.typeFields[typeFieldName(typ, f.MachineName)] = f
	if _, seen := h.storages[f.MachineName]; seen {
		return
	}
	h.storages[f.MachineName] = entity.FieldStorageDef{ID: f.FieldStorageID, MachineName: f.MachineName, FieldType: f.FieldType, Config: f.Config}
	settings, left := h.settingsOf(storageSettings, f.FieldType, f.Config)
	h.leaveSettings(SectionContentTypes, f.MachineName, left)
	h.file.Fields = append(h.file.Fields, Field{Name: f.MachineName, Type: f.FieldType, Settings: settings})
}

// typeField - the field f of the content type typ as the file has it;
// names - the type's fields by ID.
func (h *snapshot) typeField(typ string, f entity.FieldInstanceDef, names map[int]string) TypeField {
	settings, left := h.settingsOf(instanceSettings, f.FieldType, f.WidgetConfig)
	h.leaveSettings(SectionContentTypes, typeFieldName(typ, f.MachineName), left)
	if f.DefaultImageID != nil {
		h.leaveOut(SectionContentTypes, typeFieldName(typ, f.MachineName), i18n.N("default file"))
	}
	return TypeField{
		Field: f.MachineName, Label: f.Label, Required: f.Required, HiddenInForm: f.HiddenInForm,
		SortOrder: f.SortOrder, FormGroup: names[f.FormGroupIDValue()],
		ShowOnDetail: f.ShowOnDetail, ShowLabel: f.ShowLabel, RendersInBody: f.RendersInBody,
		DisplayOrder: f.DisplayOrder, PageGroup: names[f.ParentGroupIDValue()],
		DetailImageStyle: f.DetailImageStyle, ListImageStyle: f.ListImageStyle,
		Formatter: f.DetailFormatter, Layout: f.DetailLayout, DateFormat: f.DateFormat,
		GroupInForm: f.UsableInForm, GroupOnPage: f.UsableInDetail, Settings: settings,
	}
}

// readFrontPage reads what the front page lists, and the site's theme.
func (s *Site) readFrontPage(ctx context.Context, h *snapshot) error {
	info, err := s.siteInfo.Get(ctx)
	if err != nil {
		return err
	}
	h.file.FrontPage = &FrontPage{View: info.FrontFeedView}
	h.theme = service.ActiveThemeKey()
	if info.Theme != nil {
		h.theme = entity.ThemeKey(*info.Theme)
	}
	return nil
}

// leaveOut notes what of the section's thing named name the file doesn't
// have: what it is about - values, if it needs telling.
func (h *snapshot) leaveOut(section, name, setting string, values ...string) {
	h.file.LeftOut = append(h.file.LeftOut, LeftOut{Section: section, Name: name, Setting: setting, Values: values})
}

// leaveSettings notes the settings of a field, by their keys, that the
// engine doesn't know or that name what isn't there (settingsOf).
func (h *snapshot) leaveSettings(section, name string, keys []string) {
	for _, key := range keys {
		h.leaveOut(section, name, i18n.N("a setting the engine doesn't know, or of something deleted"), key)
	}
}

// leaveFiles notes the uploaded files a text of the thing shows: a file of
// settings has none of them.
func (h *snapshot) leaveFiles(section, name, text string) {
	var found []string
	for _, prefix := range []string{paths.PublicFilesURL(), paths.PrivateFilesURL} {
		re := regexp.MustCompile(regexp.QuoteMeta(prefix) + `[^\s"'()<>,?#&]+`)
		for _, address := range re.FindAllString(text, -1) {
			if !slices.Contains(found, address) {
				found = append(found, address)
			}
		}
	}
	if len(found) > 0 {
		h.leaveOut(section, name, i18n.N("the files its text shows: bring them apart"), found...)
	}
}
