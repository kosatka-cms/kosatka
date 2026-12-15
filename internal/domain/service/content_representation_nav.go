package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/htmlurl"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The taxonomy and the menus as data (entity.ItemVocabulary,
// ItemTaxonomyTerm, ItemMenuTree): in opts' language (Lang) - the terms'
// names and descriptions, the menu links' titles, their addresses under
// its prefix; the addresses absolute against opts' BaseURL. A menu
// leaves out its links to content opts' visitor may not view.

// maxTermDepth - the most parents Term walks up (a loop among them
// stops it sooner).
const maxTermDepth = 64

// Vocabularies - the taxonomy vocabularies, by their weight.
func (s *ContentRepresentation) Vocabularies(ctx context.Context) ([]entity.ItemVocabulary, error) {
	vocabularies, err := s.d.Taxonomy.Vocabularies(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the vocabularies: %w", err)
	}
	out := make([]entity.ItemVocabulary, 0, len(vocabularies))
	for _, v := range vocabularies {
		out = append(out, entity.ItemVocabulary{ID: v.ID, Name: v.Name, Description: v.Desc, TermPages: v.PublicTermPages})
	}
	return out, nil
}

// Terms - vocabulary vocabularyID's terms in its tree's order: each
// followed by the terms under it, siblings by weight, then by name; a term
// whose parent isn't in the vocabulary is a root one. A missing
// vocabulary - entity.ErrEntityNotFound.
func (s *ContentRepresentation) Terms(ctx context.Context, vocabularyID int, opts RepresentOptions) ([]entity.ItemTaxonomyTerm, error) {
	vocabulary, err := s.d.Taxonomy.VocabularyByID(ctx, vocabularyID)
	if err != nil {
		return nil, err
	}
	terms, err := s.d.Taxonomy.TermsByVocabularyID(ctx, vocabularyID)
	if err != nil {
		return nil, fmt.Errorf("listing the terms of vocabulary %d: %w", vocabularyID, err)
	}
	for i := range terms {
		terms[i].Vocabulary = *vocabulary
	}
	fields, err := s.termFields(ctx, terms, opts)
	if err != nil {
		return nil, err
	}
	t := s.termsAs(opts)
	out := make([]entity.ItemTaxonomyTerm, 0, len(terms))
	for _, at := range termTree(terms) {
		out = append(out, t.term(at.term, at.depth, fields[at.term.ID]))
	}
	return out, nil
}

// termFields - the terms' values of their vocabularies' fields as data
// (as a content item's: what they name as opts' visitor sees it), by term
// ID; a term of a vocabulary with none - absent.
func (s *ContentRepresentation) termFields(ctx context.Context, terms entity.TaxonomyTerms, opts RepresentOptions) (map[int]map[string]any, error) {
	records, err := s.d.TermFields.Records(ctx, terms)
	if err != nil || len(records) == 0 {
		return nil, err
	}
	if ctx, err = s.visitorContext(ctx, opts.User); err != nil {
		return nil, err
	}
	var sets []FieldValueSet
	for id, rec := range records {
		rec.Fields, rec.Values = opts.without(rec.Set.MachineName, rec.Fields, rec.Values)
		records[id] = rec
		sets = append(sets, FieldValueSetsWithComponents(FieldValueSet{Fields: rec.Fields, Values: rec.Values})...)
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
	t := s.termsAs(opts)
	page, err := url.Parse(t.base + "/")
	if err != nil {
		return nil, fmt.Errorf("the site's address %q: %w", t.base, err)
	}
	r := &itemRepresenter{s: s, ctx: i18n.WithLang(ctx, t.lang), lang: t.lang, page: page, refs: refs, formats: formats, styles: styles, visitor: opts.User}
	out := make(map[int]map[string]any, len(records))
	for id, rec := range records {
		out[id] = r.fields(rec.Fields, rec.Values, rec.Formats)
	}
	return out, nil
}

// Term - term id, its depth - its parents' count (in its vocabulary, up
// to one gone). A missing one - entity.ErrEntityNotFound.
func (s *ContentRepresentation) Term(ctx context.Context, id int, opts RepresentOptions) (entity.ItemTaxonomyTerm, error) {
	term, err := s.d.Taxonomy.TermByID(ctx, id)
	if err != nil {
		return entity.ItemTaxonomyTerm{}, err
	}
	depth := 0
	seen := map[int]bool{term.ID: true}
	for parentID := term.ParentID; parentID > 0 && !seen[parentID] && depth < maxTermDepth; {
		parent, err := s.d.Taxonomy.TermByID(ctx, parentID)
		if IsNotFound(err) {
			break
		}
		if err != nil {
			return entity.ItemTaxonomyTerm{}, fmt.Errorf("finding the parents of term %d: %w", id, err)
		}
		if parent.Vocabulary.ID != term.Vocabulary.ID {
			break
		}
		seen[parentID] = true
		depth++
		parentID = parent.ParentID
	}
	fields, err := s.termFields(ctx, entity.TaxonomyTerms{*term}, opts)
	if err != nil {
		return entity.ItemTaxonomyTerm{}, err
	}
	return s.termsAs(opts).term(*term, depth, fields[term.ID]), nil
}

// termAt - a term and its depth in its vocabulary's tree (termTree).
type termAt struct {
	term  entity.TaxonomyTerm
	depth int
}

// termTree - terms (sorted: by weight, then name) in their tree's order,
// each with its depth; a term whose parent isn't among them (or that is
// its own) a root, one in a loop of parents after the rest, a root.
func termTree(terms entity.TaxonomyTerms) []termAt {
	known := make(map[int]bool, len(terms))
	for _, t := range terms {
		known[t.ID] = true
	}
	children := map[int][]entity.TaxonomyTerm{}
	for _, t := range terms {
		parent := t.ParentID
		if parent == t.ID || !known[parent] {
			parent = 0
		}
		children[parent] = append(children[parent], t)
	}
	out := make([]termAt, 0, len(terms))
	seen := make(map[int]bool, len(terms))
	var under func(parent, depth int)
	under = func(parent, depth int) {
		for _, t := range children[parent] {
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			out = append(out, termAt{term: t, depth: depth})
			under(t.ID, depth+1)
		}
	}
	under(0, 0)
	for _, t := range terms {
		if !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, termAt{term: t, depth: 0})
			under(t.ID, 1)
		}
	}
	return out
}

// navRepresenter - the taxonomy's and menus' data in a language against
// a site's address.
type navRepresenter struct {
	lang string
	base string
}

// termsAs - opts' language (the default one for none) and address.
func (s *ContentRepresentation) termsAs(opts RepresentOptions) navRepresenter {
	lang := opts.Lang
	if lang == "" {
		lang, _ = entity.SiteLanguages()
	}
	base := opts.BaseURL
	if base == "" {
		base = entity.NewSystemSettings().Domain
	}
	return navRepresenter{lang: lang, base: strings.TrimSuffix(base, "/")}
}

// term - t as data, at depth in its tree (0 - a root term: no parent),
// with its fields' values (nil - none).
func (n navRepresenter) term(t entity.TaxonomyTerm, depth int, fields map[string]any) entity.ItemTaxonomyTerm {
	t = entity.LocalizeTerm(n.lang, t)
	if fields == nil {
		fields = map[string]any{}
	}
	out := entity.ItemTaxonomyTerm{ID: t.ID, Vocabulary: t.Vocabulary.ID, Name: t.Name, Depth: depth, Weight: t.Weight, Fields: fields}
	if t.Desc != "" {
		out.Description = htmlurl.Absolute(t.Desc, n.base+"/")
	}
	if t.HasPublicPage() && t.Slug != "" {
		path := entity.LocalizePath(n.lang, "/"+t.Slug)
		u := n.base + path
		out.Path, out.URL = &path, &u
	}
	if depth > 0 {
		parent := t.ParentID
		out.Parent = &parent
	}
	return out
}

// Menus - the menus: their machine names, labels and descriptions.
func (s *ContentRepresentation) Menus(ctx context.Context) ([]entity.ItemMenu, error) {
	defs, err := s.d.Menus.Menus(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the menus: %w", err)
	}
	out := make([]entity.ItemMenu, 0, len(defs))
	for _, m := range defs {
		out = append(out, entity.ItemMenu{Name: m.MachineName, Label: m.Label, Description: m.Description})
	}
	return out, nil
}

// Menu - menu name and its links as its pages show them in opts' language
// (the disabled ones and those hidden in the language left out, the
// titles translated, the links to content leading to its translation),
// without its links to content opts' visitor may not view (not published,
// without opts.Unpublished) or that is gone - nor the links under them. A
// missing menu - entity.ErrEntityNotFound.
func (s *ContentRepresentation) Menu(ctx context.Context, name string, opts RepresentOptions) (entity.ItemMenuTree, error) {
	defs, err := s.d.Menus.Menus(ctx)
	if err != nil {
		return entity.ItemMenuTree{}, fmt.Errorf("listing the menus: %w", err)
	}
	var out entity.ItemMenuTree
	found := false
	for _, m := range defs {
		if m.MachineName == name {
			out.ItemMenu, found = entity.ItemMenu{Name: m.MachineName, Label: m.Label, Description: m.Description}, true
		}
	}
	if !found {
		return entity.ItemMenuTree{}, fmt.Errorf("menu %q: %w", name, entity.ErrEntityNotFound)
	}
	tree, err := s.d.Menus.ResolvedTree(ctx, name)
	if err != nil {
		return entity.ItemMenuTree{}, err
	}
	n := s.termsAs(opts)
	tree = LocalizeMenuTree(ctx, tree, n.lang)
	var ids []int
	collectMenuNodeIDs(tree, &ids)
	viewable, err := s.viewable(ctx, ids, opts)
	if err != nil {
		return entity.ItemMenuTree{}, err
	}
	out.Items = n.menuLinks(tree, viewable)
	return out, nil
}

// viewable - which of the content items ids opts' visitor may view
// (published ones only without opts.Unpublished).
func (s *ContentRepresentation) viewable(ctx context.Context, ids []int, opts RepresentOptions) (map[int]bool, error) {
	user := opts.User
	out := map[int]bool{}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return out, nil
	}
	vctx, err := s.visitorContext(ctx, user)
	if err != nil {
		return nil, err
	}
	nodes, err := s.d.Refs.Nodes.ByIDs(vctx, ids)
	if err != nil {
		return nil, fmt.Errorf("finding the menu's content items: %w", err)
	}
	for id, n := range nodes {
		if (opts.Unpublished || n.IsPublic()) && s.d.Auth.CanViewNode(vctx, &n, user) {
			out[id] = true
		}
	}
	return out, nil
}

// menuTargets - each link type's target type in the data.
var menuTargets = map[entity.MenuLinkType]string{
	entity.MenuLinkNode: entity.MenuTargetContent,
	entity.MenuLinkTerm: entity.MenuTargetTerm,
	entity.MenuLinkView: entity.MenuTargetView,
	entity.MenuLinkURL:  entity.MenuTargetURL,
}

// menuLinks - tree's links as data, without those to content not
// viewable (and the links under them).
func (n navRepresenter) menuLinks(tree []MenuTreeItem, viewable map[int]bool) []entity.ItemMenuLink {
	out := make([]entity.ItemMenuLink, 0, len(tree))
	for _, it := range tree {
		if it.LinkType == entity.MenuLinkNode && !viewable[it.NodeID] {
			continue
		}
		link := entity.ItemMenuLink{ID: it.ID, Title: it.Title, Target: entity.ItemMenuTarget{Type: menuTargets[it.LinkType]},
			Children: n.menuLinks(it.Children, viewable)}
		if link.Target.Type == "" {
			link.Target.Type = entity.MenuTargetURL
		}
		if it.TargetID > 0 {
			id := it.TargetID
			link.Target.ID = &id
		}
		switch {
		case it.Broken:
		case strings.HasPrefix(it.URL, "/") && !strings.HasPrefix(it.URL, "//"):
			path, u := it.URL, n.base+it.URL
			link.Path, link.URL = &path, &u
		default:
			u := it.URL
			link.URL = &u
		}
		out = append(out, link)
	}
	return out
}
