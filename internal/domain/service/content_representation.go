package service

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
	"github.com/kosatka-cms/kosatka/pkg/htmlurl"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// The content representation: the site's content as data
// (entity.ContentItem) - a content item's own properties and its fields'
// values, as a visitor sees them on the site: the content they may view
// (CanViewNode, the visitor's queries), its texts rendered as its page
// renders them, its addresses absolute. The content API gives it as JSON;
// a module gets it through the SDK (modulekit.Deps.Content).

// RepresentOptions - for whom and where the content is represented.
type RepresentOptions struct {
	// BaseURL - the site's address the content's addresses are absolute
	// against ("https://example.com"; "" - the site's URL, SiteDomain).
	BaseURL string
	// User - whose eyes: the content they may view, the e-mail addresses
	// hidden from harvesters shown to them (nil - a guest's).
	User *entity.User
	// Unpublished - the content not published (drafts, on moderation)
	// the visitor may view too; false - published content only, whoever
	// views it (a draft is as missing, a menu's link to it left out).
	Unpublished bool
	// Lang - the language of what has none of its own: the terms' names
	// and descriptions, the menus' titles and links ("" - the site's
	// default); a content item is in its own.
	Lang string
	// Exclude - the fields left out, by type: a content type's machine
	// name, or a field set's (the type of a components field's items) - the
	// machine names of its fields that aren't given. A field left out
	// isn't rendered, nor what it names read, nor does it make the
	// item's meta description.
	Exclude map[string][]string
}

// without - the fields of type typ and their values without those opts
// leave out (Exclude), the items of its components fields' too; fields and
// values as they are when it leaves out none.
func (o RepresentOptions) without(typ string, fields entity.FieldInstanceDefs, values map[int]any) (entity.FieldInstanceDefs, map[int]any) {
	if len(o.Exclude) == 0 {
		return fields, values
	}
	keptFields := make(entity.FieldInstanceDefs, 0, len(fields))
	keptValues := make(map[int]any, len(values))
	for _, f := range fields {
		if slices.Contains(o.Exclude[typ], f.MachineName) {
			continue
		}
		keptFields = append(keptFields, f)
		v, ok := values[f.ID]
		if !ok {
			continue
		}
		if items, isItems := v.([]entity.Component); isItems && f.FieldType == entity.FieldTypeComponents {
			kept := make([]entity.Component, len(items))
			for i, b := range items {
				b.Fields, b.Values = o.without(b.Type, b.Fields, b.Values)
				kept[i] = b
			}
			v = kept
		}
		keptValues[f.ID] = v
	}
	return keptFields, keptValues
}

// ContentRepresentationDeps - what NewContentRepresentation builds on.
type ContentRepresentationDeps struct {
	Auth interface {
		CanViewNode(ctx context.Context, node *entity.Node, user *entity.User) bool
		ContentVisitor(ctx context.Context, user *entity.User) (entity.ContentVisitor, error)
		HasPermission(ctx context.Context, user *entity.User, permission string) bool
	}
	// ContentTypes - the content types (not the field sets) and their
	// fields.
	ContentTypes interface {
		ContentTypes(ctx context.Context) (entity.ContentTypeDefs, error)
		FieldsByContentTypeID(ctx context.Context, contentTypeID int) (entity.FieldInstanceDefs, error)
	}
	// Dynamic - a content type's items' repository.
	Dynamic func(entity.ContentTypeDef, entity.FieldInstanceDefs) entity.DynamicContentRepository
	// Nodes - a content item by its address (BySlug); the IDs of a
	// list's (ContentIDs: of ctx's visitor).
	Nodes interface {
		BySlug(ctx context.Context, slug string) (*entity.Node, error)
		ContentIDs(ctx context.Context, q entity.ContentQuery) ([]int, int, error)
	}
	// Refs - what the fields name (LoadFieldRefs); its Nodes - the items
	// asked for, too.
	Refs        FieldRefSources
	TextFormats interface {
		TextFormats(ctx context.Context) (entity.TextFormatDefs, error)
	}
	ImageStyles interface {
		ImageStyles(ctx context.Context) (entity.ImageStyleDefs, error)
	}
	// Images - the texts' pictures as their pages show them (image
	// styles, the lightbox's links: htmlimages.ContentProcessor); nil -
	// as written.
	Images interface{ ProcessImages(string) string }
	// SEO - the page titles and descriptions of the SEO templates; nil -
	// the items' own.
	SEO *SEOService
	// Taxonomy - the vocabularies and their terms.
	Taxonomy interface {
		Vocabularies(ctx context.Context) (entity.TaxonomyVocabularies, error)
		VocabularyByID(ctx context.Context, id int) (*entity.TaxonomyVocabulary, error)
		TermByID(ctx context.Context, id int) (*entity.TaxonomyTerm, error)
		TermsByVocabularyID(ctx context.Context, vocabularyID int) (entity.TaxonomyTerms, error)
	}
	// TermFields - the terms' values of their vocabularies' fields; nil -
	// none.
	TermFields *TermFieldReader
	// Menus - the menus and their links' trees, as the site's pages show
	// them.
	Menus interface {
		Menus(ctx context.Context) (entity.MenuDefs, error)
		ResolvedTree(ctx context.Context, machineName string) ([]MenuTreeItem, error)
	}
}

// ContentRepresentation - the content representation (see above).
type ContentRepresentation struct {
	d ContentRepresentationDeps
}

// NewContentRepresentation - the content representation on d.
func NewContentRepresentation(d ContentRepresentationDeps) *ContentRepresentation {
	return &ContentRepresentation{d: d}
}

// SetSEO gives the items the SEO templates' page titles and descriptions
// (wiring: the SEO service comes after the modules, which get this).
func (s *ContentRepresentation) SetSEO(seo *SEOService) { s.d.SEO = seo }

// Node - content item id as opts' visitor sees it. One they may not view,
// one not published without opts.Unpublished, a module's own type's (a
// forum topic: not a content type's) - entity.ErrEntityNotFound, as a
// missing one.
func (s *ContentRepresentation) Node(ctx context.Context, id int, opts RepresentOptions) (entity.ContentItem, error) {
	items, err := s.Nodes(ctx, []int{id}, opts)
	if err != nil {
		return entity.ContentItem{}, err
	}
	if len(items) == 0 {
		return entity.ContentItem{}, fmt.Errorf("content item %d: %w", id, entity.ErrEntityNotFound)
	}
	return items[0], nil
}

// ByPath - the content item at path, its page's address on the site
// ("/news/x", "/en/news/x", "/node/12"; an absolute address - its path),
// as Node.
func (s *ContentRepresentation) ByPath(ctx context.Context, path string, opts RepresentOptions) (entity.ContentItem, error) {
	slug, id := nodePathOf(path)
	if id > 0 {
		return s.Node(ctx, id, opts)
	}
	notFound := fmt.Errorf("content at %q: %w", path, entity.ErrEntityNotFound)
	if slug == "" {
		return entity.ContentItem{}, notFound
	}
	vctx, err := s.visitorContext(ctx, opts.User)
	if err != nil {
		return entity.ContentItem{}, err
	}
	n, err := s.d.Nodes.BySlug(vctx, slug)
	if IsNotFound(err) {
		return entity.ContentItem{}, notFound
	}
	if err != nil {
		return entity.ContentItem{}, fmt.Errorf("finding the content at %q: %w", path, err)
	}
	return s.Node(ctx, n.ID, opts)
}

// nodePathOf - path's slug (without its language's prefix), or the ID of
// a /node/<id> address.
func nodePathOf(path string) (slug string, id int) {
	if u, err := url.Parse(strings.TrimSpace(path)); err == nil {
		path = u.Path
	}
	path = strings.Trim(path, "/")
	if prefix, rest, ok := strings.Cut(path, "/"); ok {
		if _, isLang := entity.LanguageOfPrefix(prefix); isLang {
			path = rest
		}
	} else if _, isLang := entity.LanguageOfPrefix(path); isLang {
		return "", 0
	}
	if rest, ok := strings.CutPrefix(path, "node/"); ok {
		if n, err := strconv.Atoi(rest); err == nil && n > 0 {
			return "", n
		}
	}
	return path, 0
}

// Nodes - Node of each of ids, in their order, read together (a query
// per value table and per kind of what the fields name, not per item);
// one Node wouldn't give is left out.
func (s *ContentRepresentation) Nodes(ctx context.Context, ids []int, opts RepresentOptions) ([]entity.ContentItem, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return []entity.ContentItem{}, nil
	}
	ctx, err := s.visitorContext(ctx, opts.User)
	if err != nil {
		return nil, err
	}
	dcs, err := s.load(ctx, ids, opts.User, opts.Unpublished)
	if err != nil {
		return nil, err
	}
	return s.represent(ctx, dcs, opts)
}

// Query - the content items q names, as opts' visitor sees them, in q's
// order, and how many there are in all (q's Limit and Offset aside): in
// q.Statuses, of content types (not field sets; of q.Types only, when it
// names some), without what the visitor may not view - in the count too.
// Statuses other than published count only with opts.Unpublished, for a
// visitor who may view any unpublished content (PermViewUnpublished):
// else the list is of published items. The items are read together, as
// Nodes reads them.
func (s *ContentRepresentation) Query(ctx context.Context, q entity.ContentQuery, opts RepresentOptions) ([]entity.ContentItem, int, error) {
	defs, err := s.d.ContentTypes.ContentTypes(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("loading the content types: %w", err)
	}
	var types []string
	for _, def := range defs {
		if !def.Embedded && (len(q.Types) == 0 || slices.Contains(q.Types, def.MachineName)) {
			types = append(types, def.MachineName)
		}
	}
	if len(types) == 0 {
		return []entity.ContentItem{}, 0, nil
	}
	q.Types = types
	if !opts.Unpublished || !s.d.Auth.HasPermission(ctx, opts.User, PermViewUnpublished) {
		q.Statuses = nil
	}
	vctx, err := s.visitorContext(ctx, opts.User)
	if err != nil {
		return nil, 0, err
	}
	ids, total, err := s.d.Nodes.ContentIDs(vctx, q)
	if err != nil {
		return nil, 0, fmt.Errorf("listing the content: %w", err)
	}
	items, err := s.Nodes(ctx, ids, opts)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// visitorContext - ctx whose content queries are user's (nil - a
// guest's): what they may not view, left out.
func (s *ContentRepresentation) visitorContext(ctx context.Context, user *entity.User) (context.Context, error) {
	v, err := s.d.Auth.ContentVisitor(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("finding what the visitor may view: %w", err)
	}
	return entity.WithContentVisitor(ctx, v), nil
}

// load - the items of ids user may view (published ones only without
// unpublished), with their values, in ids' order: each type's read
// together.
func (s *ContentRepresentation) load(ctx context.Context, ids []int, user *entity.User, unpublished bool) ([]*entity.DynamicContent, error) {
	nodes, err := s.d.Refs.Nodes.ByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("finding the content items: %w", err)
	}
	byType := map[string][]int{}
	for _, id := range ids {
		if n, ok := nodes[id]; ok {
			byType[string(n.Type)] = append(byType[string(n.Type)], id)
		}
	}
	if len(byType) == 0 {
		return nil, nil
	}
	defs, err := s.d.ContentTypes.ContentTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the content types: %w", err)
	}
	loaded := map[int]*entity.DynamicContent{}
	for _, def := range defs {
		typeIDs := byType[def.MachineName]
		if len(typeIDs) == 0 || def.Embedded {
			continue
		}
		fields, err := s.d.ContentTypes.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			return nil, fmt.Errorf("loading the fields of %s: %w", def.MachineName, err)
		}
		dcs, err := s.d.Dynamic(def, fields.SortByDisplayOrder()).ByNodeIDs(ctx, typeIDs)
		if err != nil {
			return nil, fmt.Errorf("loading the content items of %s: %w", def.MachineName, err)
		}
		for id, dc := range dcs {
			if (unpublished || dc.Node.IsPublic()) && s.d.Auth.CanViewNode(ctx, &dc.Node, user) {
				loaded[id] = dc
			}
		}
	}
	out := make([]*entity.DynamicContent, 0, len(loaded))
	for _, id := range ids {
		if dc, ok := loaded[id]; ok {
			out = append(out, dc)
		}
	}
	return out, nil
}

// represent - dcs as data, what their fields name read together.
func (s *ContentRepresentation) represent(ctx context.Context, dcs []*entity.DynamicContent, opts RepresentOptions) ([]entity.ContentItem, error) {
	out := make([]entity.ContentItem, 0, len(dcs))
	if len(dcs) == 0 {
		return out, nil
	}
	// What is given of each: its fields but those left out.
	given := make([]entity.DynamicContent, len(dcs))
	var sets []FieldValueSet
	for i, dc := range dcs {
		given[i] = *dc
		given[i].Fields, given[i].Values = opts.without(string(dc.Node.Type), dc.Fields, dc.Values)
		sets = append(sets, FieldValueSetsWithComponents(FieldValueSet{Fields: given[i].Fields, Values: given[i].Values})...)
	}
	refs, err := LoadFieldRefs(ctx, s.d.Refs, RefAll, sets...)
	if err != nil {
		return nil, err
	}
	formats, err := s.formatNames(ctx, sets)
	if err != nil {
		return nil, err
	}
	styles, err := s.imageStyles(ctx, sets)
	if err != nil {
		return nil, err
	}
	base := opts.BaseURL
	if base == "" {
		base = entity.NewSystemSettings().Domain
	}
	base = strings.TrimSuffix(base, "/")
	defLang, _ := entity.SiteLanguages()
	for i := range given {
		dc := &given[i]
		lang := dc.Node.Langcode
		if lang == "" {
			lang = defLang
		}
		page, _ := url.Parse(base + dc.Node.URL())
		r := &itemRepresenter{s: s, ctx: i18n.WithLang(ctx, lang), lang: lang, page: page, refs: refs, formats: formats, styles: styles, visitor: opts.User}
		out = append(out, r.item(dc))
	}
	return out, nil
}

// formatNames - the text formats' machine names by ID, read when sets
// have a text with HTML.
func (s *ContentRepresentation) formatNames(ctx context.Context, sets []FieldValueSet) (map[int]string, error) {
	names := map[int]string{}
	if !anyField(sets, func(f entity.FieldInstanceDef) bool { return f.RichText() }) {
		return names, nil
	}
	formats, err := s.d.TextFormats.TextFormats(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the text formats: %w", err)
	}
	for _, f := range formats {
		names[f.ID] = f.MachineName
	}
	return names, nil
}

// imageStyles - the site's image styles' names, read when sets have an
// image field.
func (s *ContentRepresentation) imageStyles(ctx context.Context, sets []FieldValueSet) ([]string, error) {
	if !anyField(sets, func(f entity.FieldInstanceDef) bool { return f.FieldType == entity.FieldTypeImage }) {
		return nil, nil
	}
	defs, err := s.d.ImageStyles.ImageStyles(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the image styles: %w", err)
	}
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.Name)
	}
	return names, nil
}

// anyField - whether a field of sets is such.
func anyField(sets []FieldValueSet, such func(entity.FieldInstanceDef) bool) bool {
	for _, set := range sets {
		for _, f := range set.Fields {
			if such(f) {
				return true
			}
		}
	}
	return false
}

// itemRepresenter - one item's representation: its ctx (the visitor's,
// in its language), its page's address (what its addresses are absolute
// against) and what the items' fields name.
type itemRepresenter struct {
	s       *ContentRepresentation
	ctx     context.Context
	lang    string
	page    *url.URL
	refs    FieldRefs
	formats map[int]string
	styles  []string
	visitor *entity.User
}

// item - dc as data.
func (r *itemRepresenter) item(dc *entity.DynamicContent) entity.ContentItem {
	n := dc.Node
	zone := sitetime.Location()
	seo := entity.NodePageSEO(n, dc.GetContent())
	if r.s.d.SEO != nil {
		seo = r.s.d.SEO.Apply(r.ctx, *dc, seo)
	}
	item := entity.ContentItem{
		ID:       n.ID,
		Type:     string(n.Type),
		Title:    n.Title,
		URL:      r.page.String(),
		Path:     n.URL(),
		Langcode: r.lang,
		Created:  n.CreatedAt.In(zone),
		Updated:  n.UpdatedAt.In(zone),
		Status:   entity.NodeContentStatus(n),
		Promote:  n.Promote,
		Sticky:   n.Sticky,
		Meta:     entity.ItemMeta{Title: seo.Title, Description: seo.Description},
		Fields:   r.fields(dc.Fields, dc.Values, dc.TextFormats),
	}
	if n.CreatedBy.ID > 0 {
		author := r.user(n.CreatedBy)
		item.Author = &author
	}
	return item
}

// fields - the values of fields (values, their texts' formats) by
// machine name; a group - none.
func (r *itemRepresenter) fields(fields entity.FieldInstanceDefs, values map[int]any, formats map[int]int) map[string]any {
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		represent, ok := representFieldTypes[f.FieldType]
		if !ok || represent == nil {
			continue
		}
		out[f.MachineName] = represent(r, f, values[f.ID], formats[f.ID])
	}
	return out
}

// representFieldTypes - each field type's value as data (see
// entity.ContentItem); nil - none (a group). Every field type is here
// (TestContentRepresentationFieldTypes). Set in init: a components field's
// items are fields again.
var representFieldTypes map[entity.ContentTypeFieldType]func(r *itemRepresenter, f entity.FieldInstanceDef, v any, formatID int) any

func init() {
	representFieldTypes = map[entity.ContentTypeFieldType]func(r *itemRepresenter, f entity.FieldInstanceDef, v any, formatID int) any{
		entity.FieldTypeText: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, formatID int) any {
			s, _ := v.(string)
			if s == "" {
				return nil
			}
			if !f.RichText() {
				return s
			}
			return r.text(s, formatID)
		},
		entity.FieldTypeEmail: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			// Hidden from harvesters (on the page, written out by a script):
			// a guest's data has it not.
			if s, _ := v.(string); s != "" && (f.EmailPlain() || r.visitor != nil) {
				return s
			}
			return nil
		},
		entity.FieldTypePhone: func(_ *itemRepresenter, _ entity.FieldInstanceDef, v any, _ int) any {
			if s, _ := v.(string); s != "" {
				return s
			}
			return nil
		},
		entity.FieldTypeNumber: func(_ *itemRepresenter, _ entity.FieldInstanceDef, v any, _ int) any {
			if n, ok := v.(float64); ok {
				return n
			}
			return nil
		},
		entity.FieldTypeBool: func(_ *itemRepresenter, _ entity.FieldInstanceDef, v any, _ int) any {
			if b, ok := v.(bool); ok {
				return b
			}
			return nil
		},
		entity.FieldTypeDate: func(_ *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var dates []entity.ItemDate
			for _, d := range entity.DateValues(v) {
				if d.Start.IsZero() {
					continue
				}
				item := entity.ItemDate(d)
				if d.WithTime {
					item.Start = d.Start.In(sitetime.Location())
					if d.HasEnd() {
						item.End = d.End.In(sitetime.Location())
					}
				}
				dates = append(dates, item)
			}
			return cardinality(f, dates)
		},
		entity.FieldTypeList: func(_ *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var options []entity.ItemOption
			for _, li := range f.ListItems(v) {
				options = append(options, entity.ItemOption{Value: li.Value, Label: li.Label})
			}
			return cardinality(f, options)
		},
		entity.FieldTypeTaxonomy: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var terms []entity.ItemTerm
			for _, t := range r.refs.FieldTerms(v) {
				term := entity.ItemTerm{ID: t.ID, Name: entity.TranslatedText(r.lang, entity.TextTermName, strconv.Itoa(t.ID), t.Name)}
				if t.HasPublicPage() {
					u := r.abs(entity.LocalizePath(r.lang, "/"+t.Slug))
					term.URL = &u
				}
				terms = append(terms, term)
			}
			return cardinality(f, terms)
		},
		entity.FieldTypeReference: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var refs []entity.ItemReference
			for _, n := range r.refs.PublicFieldNodes(v) {
				refs = append(refs, entity.ItemReference{ID: n.ID, Type: string(n.Type), Title: n.Title, URL: r.abs(n.URL())})
			}
			return cardinality(f, refs)
		},
		entity.FieldTypeImage: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var images []entity.ItemImage
			// Its own: the field's default picture is the page's, not data.
			for _, file := range pick(r.refs.Files, entity.FileIDs(v)) {
				if !file.Private() {
					images = append(images, r.image(file))
				}
			}
			return cardinality(f, images)
		},
		entity.FieldTypeFile: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var files []entity.ItemFile
			for _, file := range pick(r.refs.Files, entity.FileIDs(v)) {
				if !file.Private() {
					files = append(files, entity.ItemFile{ID: file.ID, URL: r.abs(imageurl.Original(file).URI), Name: file.DownloadName(), Size: file.SizeBytes, MIME: file.MimeType})
				}
			}
			return cardinality(f, files)
		},
		entity.FieldTypeLink: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var links []entity.ItemLink
			for _, l := range entity.Links(v) {
				if l.URL != "" {
					links = append(links, entity.ItemLink{URL: r.abs(l.URL), Title: l.Title})
				}
			}
			return cardinality(f, links)
		},
		entity.FieldTypeLocation: func(_ *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var locations []entity.ItemLocation
			for _, l := range entity.Locations(v) {
				locations = append(locations, entity.ItemLocation(l))
			}
			return cardinality(f, locations)
		},
		entity.FieldTypeUser: func(r *itemRepresenter, f entity.FieldInstanceDef, v any, _ int) any {
			var users []entity.ItemUser
			for _, u := range r.refs.FieldUsers(v) {
				users = append(users, r.user(u))
			}
			return cardinality(f, users)
		},
		entity.FieldTypeComponents: func(r *itemRepresenter, _ entity.FieldInstanceDef, v any, _ int) any {
			components := []entity.ItemComponent{}
			for _, b := range entity.Components(v) {
				components = append(components, entity.ItemComponent{ID: b.ID, Type: b.Type, Fields: r.fields(b.Fields, b.Values, b.TextFormats)})
			}
			return components
		},
		entity.FieldTypeGroup: nil,
	}
}

// cardinality - a field's values as its data: a field of several - all of
// them (none - empty), of one - the first (none - nil).
func cardinality[T any](f entity.FieldInstanceDef, values []T) any {
	if f.ManyValues() {
		if values == nil {
			values = []T{}
		}
		return values
	}
	if len(values) == 0 {
		return nil
	}
	return values[0]
}

// text - a text's HTML as its page renders it: its pictures in their
// styles, its format's filters, its embeds for the visitor; without the
// "read more" marker, its addresses absolute.
func (r *itemRepresenter) text(s string, formatID int) entity.ItemText {
	if r.s.d.Images != nil {
		s = r.s.d.Images.ProcessImages(s)
	}
	s = ApplyTextFilters(r.ctx, s, formatID)
	// The embeds' assets are the page's: their marks go.
	s = string(resolveModuleAssets(ResolveEmbeds(r.ctx, []byte(s))))
	s = strings.ReplaceAll(s, htmlsanitize.BreakMarker, "")
	out := entity.ItemText{HTML: htmlurl.Absolute(s, r.page.String())}
	if name, ok := r.formats[formatID]; ok {
		out.Format = &name
	}
	return out
}

// image - file as data: the original and its derivatives in the site's
// image styles.
func (r *itemRepresenter) image(file entity.File) entity.ItemImage {
	img := entity.ItemImage{ID: file.ID, URL: r.abs(imageurl.Original(file).URI), Alt: file.Alt, Width: file.Width, Height: file.Height, MIME: file.MimeType,
		Styles: make(map[string]entity.ItemImageStyle, len(r.styles))}
	for _, style := range r.styles {
		p := imageurl.StyledPicture(file, style)
		img.Styles[style] = entity.ItemImageStyle{URL: r.abs(p.Src), Width: p.Width, Height: p.Height}
	}
	return img
}

// user - u as content shows them: their name and profile.
func (r *itemRepresenter) user(u entity.User) entity.ItemUser {
	return entity.ItemUser{ID: u.ID, Name: u.Username, URL: r.abs(entity.UserURL(u.Slug))}
}

// abs - ref absolute against the item's page.
func (r *itemRepresenter) abs(ref string) string {
	return htmlurl.Resolve(r.page, ref)
}
