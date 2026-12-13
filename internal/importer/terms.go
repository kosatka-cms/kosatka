package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// vocabularyInfo - what a vocabulary's terms are made with: their address
// prefix, whether they have pages.
type vocabularyInfo struct {
	prefix string
	public bool
}

// Vocabulary - the ID of the vocabulary of slug; created when missing
// (named name, its terms' pages public under the slug): created tells.
func (imp *Import) Vocabulary(ctx context.Context, vocabularySlug, name string) (int, bool, error) {
	c := imp.client(ctx)
	id, err := c.TaxonomyVocabulary.Query().Where(taxonomyvocabulary.Slug(vocabularySlug)).OnlyID(ctx)
	if err == nil || !generated.IsNotFound(err) {
		return id, false, err
	}
	if err := imp.write(); err != nil {
		return 0, false, err
	}
	v, err := c.TaxonomyVocabulary.Create().
		SetName(truncate(name, 100)).SetSlug(vocabularySlug).SetTermPathPrefix(vocabularySlug).SetPublicTermPages(true).
		SetCreatedBy(imp.user).SetCreatedAt(imp.now).SetUpdatedAt(imp.now).
		Save(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("the vocabulary %q: %w", vocabularySlug, err)
	}
	return v.ID, true, nil
}

// Term - the term t: the vocabulary's term at t's address, else a new
// one; created tells.
func (imp *Import) Term(ctx context.Context, t Term) (TermRef, bool, error) {
	v, err := imp.vocabulary(ctx, t.Vocabulary)
	if err != nil {
		return TermRef{}, false, err
	}
	name := truncate(strings.TrimSpace(t.Name), 100)
	base := slug.Generate(t.Slug)
	if base == "" {
		base = slug.Generate(name)
	}
	base = v.termPath(base)
	found, err := imp.client(ctx).TaxonomyTermData.Query().Where(taxonomytermdata.Vid(t.Vocabulary), taxonomytermdata.Slug(base)).Only(ctx)
	switch {
	case err == nil:
		return TermRef{ID: found.ID, Path: found.Slug, Public: v.public}, false, nil
	case !generated.IsNotFound(err):
		return TermRef{}, false, err
	}
	ref, err := imp.createTerm(ctx, t.Vocabulary, name, base, t.Description)
	return ref, err == nil, err
}

// termPath - the address of a vocabulary's term of the slug base ("" - a
// name of no letters an address takes: "term").
func (v vocabularyInfo) termPath(base string) string {
	if base == "" {
		base = "term"
	}
	if v.prefix != "" {
		base = v.prefix + "/" + base
	}
	return base
}

// createTerm adds a term to the vocabulary vid at the address base, with
// -1, -2… when it's taken ("" name - the address's last part).
func (imp *Import) createTerm(ctx context.Context, vid int, name, base, description string) (TermRef, error) {
	if err := imp.write(); err != nil {
		return TermRef{}, err
	}
	v, err := imp.vocabulary(ctx, vid)
	if err != nil {
		return TermRef{}, err
	}
	c := imp.client(ctx)
	// The address free in every vocabulary, as the site's own terms get.
	path := base
	for i := 1; ; i++ {
		taken, err := c.TaxonomyTermData.Query().Where(taxonomytermdata.Slug(path)).Exist(ctx)
		if err != nil {
			return TermRef{}, err
		}
		if !taken {
			break
		}
		path = fmt.Sprintf("%s-%d", base, i)
	}
	if name == "" {
		name = path[strings.LastIndexByte(path, '/')+1:]
	}
	q := c.TaxonomyTermData.Create().
		SetVid(vid).SetName(name).SetSlug(path).SetWeight(0).
		SetCreatedBy(imp.user).SetCreatedAt(imp.now).SetUpdatedAt(imp.now)
	if d := strings.TrimSpace(description); d != "" {
		q = q.SetDescription(d)
	}
	row, err := q.Save(ctx)
	if err != nil {
		return TermRef{}, fmt.Errorf("the term %q: %w", name, err)
	}
	return TermRef{ID: row.ID, Path: row.Slug, Public: v.public}, nil
}

// TermByID - the term of id.
func (imp *Import) TermByID(ctx context.Context, id int) (TermRef, error) {
	row, err := imp.client(ctx).TaxonomyTermData.Get(ctx, id)
	if err != nil {
		return TermRef{}, err
	}
	v, err := imp.vocabulary(ctx, row.Vid)
	if err != nil {
		return TermRef{}, err
	}
	return TermRef{ID: row.ID, Path: row.Slug, Public: v.public}, nil
}

// SetTermParent puts the term id under parent.
func (imp *Import) SetTermParent(ctx context.Context, id, parent int) error {
	if err := imp.write(); err != nil {
		return err
	}
	if err := imp.client(ctx).TaxonomyTermData.UpdateOneID(id).SetParentID(parent).Exec(ctx); err != nil {
		return fmt.Errorf("the parent of term %d: %w", id, err)
	}
	return nil
}

// vocabulary - what the vocabulary vid's terms are made with (as the
// site's own: its prefix, else its name's).
func (imp *Import) vocabulary(ctx context.Context, vid int) (vocabularyInfo, error) {
	if v, ok := imp.vocabularies[vid]; ok {
		return v, nil
	}
	row, err := imp.client(ctx).TaxonomyVocabulary.Get(ctx, vid)
	if err != nil {
		return vocabularyInfo{}, fmt.Errorf("vocabulary %d: %w", vid, err)
	}
	prefix := service.NormalizeTermPathPrefix(row.TermPathPrefix)
	if prefix == "" {
		prefix = service.NormalizeTermPathPrefix(row.Name)
	}
	v := vocabularyInfo{prefix: prefix, public: row.PublicTermPages}
	imp.vocabularies[vid] = v
	return v, nil
}
