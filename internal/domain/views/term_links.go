package views

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TermLinks - where the rows of a View of terms link
// (entity.ViewDisplayDef.TermLinkDisplayID): a term whose vocabulary the
// list at path has an exposed filter for links to that list filtered by
// it (?<the filter's parameter>=<the term's ID>), any other to its page
// ("" - its vocabulary has no term pages). The zero value links every
// term to its page.
type TermLinks struct {
	// path - the list's path, no leading "/"; params - its filters'
	// parameters by vocabulary ID.
	path   string
	params map[int]string
}

// URL - the address term t links to in language lang.
func (l TermLinks) URL(lang string, t entity.TaxonomyTerm) string {
	if param, ok := l.params[t.Vocabulary.ID]; ok {
		return entity.LocalizePath(lang, "/"+l.path) + "?" + url.Values{param: {strconv.Itoa(t.ID)}}.Encode()
	}
	if t.HasPublicPage() {
		return entity.LocalizePath(lang, "/"+t.Slug)
	}
	return ""
}

// LinksTerms - the rows of a View of terms can link to display d: an
// enabled page display of content at a path without an argument (the
// "Terms link to" setting's choices).
func LinksTerms(d entity.ViewDisplayDef) bool {
	return d.DisplayType == entity.ViewDisplayTypePage && !d.IsDefault && d.IsContent() && d.Status == 1 &&
		d.URLPath != "" && !strings.Contains(d.URLPath, entity.ViewURLArgument)
}

// TermLinksOf - see Service.TermLinksOf.
func (s *DefaultService) TermLinksOf(ctx context.Context, view entity.ViewDisplayDef) (TermLinks, error) {
	if view.TermLinkDisplayID == nil {
		return TermLinks{}, nil
	}
	target, err := s.repository.ViewByID(ctx, *view.TermLinkDisplayID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return TermLinks{}, nil
	}
	if err != nil {
		return TermLinks{}, fmt.Errorf("finding the list a View's terms link to (viewID %v): %w", view.ID, err)
	}
	if !LinksTerms(*target) {
		return TermLinks{}, nil
	}
	cfg, err := s.PublishedConfig(ctx, *target)
	if err != nil {
		return TermLinks{}, fmt.Errorf("loading the list a View's terms link to (viewID %v): %w", view.ID, err)
	}
	params := map[int]string{}
	for _, f := range cfg.Filters {
		if !f.Exposed || f.ExposedParam == "" || f.FieldStorageID == nil || f.ViaFieldStorageID != nil ||
			(f.Operator != entity.ViewFilterOperatorEq && f.Operator != entity.ViewFilterOperatorIn) {
			continue
		}
		fs, err := s.contentTypeRepo.FieldStorageByID(ctx, *f.FieldStorageID)
		if errors.Is(err, entity.ErrEntityNotFound) {
			continue
		}
		if err != nil {
			return TermLinks{}, fmt.Errorf("loading a filter's field of the list a View's terms link to (viewID %v): %w", view.ID, err)
		}
		if fs.FieldType != entity.FieldTypeTaxonomy {
			continue
		}
		if _, ok := params[fs.VocabularyID()]; !ok {
			params[fs.VocabularyID()] = f.ExposedParam
		}
	}
	return TermLinks{path: target.URLPath, params: params}, nil
}
