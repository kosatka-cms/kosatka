package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// termKey - a term's source ID: its taxonomy and slug (the posts name
// their terms so).
func termKey(taxonomy, wpSlug string) string { return taxonomy + ":" + wpSlug }

// importTerms brings the export's categories (with their parents) and
// tags - a term already in the vocabulary (the same address) is used as
// it is - and the redirects from their WordPress addresses.
func (im *importer) importTerms(ctx context.Context) error {
	parents := map[int]string{}
	for _, t := range im.scan.site.Terms {
		if _, ok := im.vocabularies[t.Taxonomy]; !ok {
			continue
		}
		id, err := im.term(ctx, t.Taxonomy, t.Slug, t.Name, t.Description)
		if err != nil {
			return err
		}
		if t.Parent != "" {
			parents[id] = termKey(t.Taxonomy, t.Parent)
		}
	}
	for id, parent := range parents {
		pid, ok := im.terms[parent]
		if !ok || pid == id {
			continue
		}
		if err := im.imp.SetTermParent(ctx, id, pid); err != nil {
			return err
		}
	}
	return im.termRedirects(ctx)
}

// term - the ID of the term of WordPress's taxonomy and slug: brought
// earlier, found by its address, or created.
func (im *importer) term(ctx context.Context, taxonomy, wpSlug, name, description string) (int, error) {
	key := termKey(taxonomy, wpSlug)
	if id, ok := im.terms[key]; ok {
		return id, nil
	}
	if id, ok := im.imported(kindTerm, key); ok {
		im.terms[key] = id
		return id, nil
	}
	ref, created, err := im.imp.Term(ctx, importkit.Term{
		Vocabulary: im.vocabularies[taxonomy], Slug: decodeSlug(wpSlug), Name: unescape(name), Description: description,
	})
	if err != nil {
		return 0, err
	}
	im.terms[key] = ref.ID
	if created {
		im.rep.Terms++
	}
	return ref.ID, im.record(ctx, kindTerm, key, ref.ID)
}

// wpTermBases - the address bases of WordPress's categories and tags.
// Settings → Permalinks may have others; the export doesn't say.
var wpTermBases = map[string]string{wxr.TaxonomyCategory: "category", wxr.TaxonomyTag: "tag"}

// termRedirects adds the redirects from the categories' and the tags'
// WordPress addresses to their pages here: /category/<parents>/<slug>/
// (and /category/<slug>/, which WordPress answers too), /tag/<slug>/,
// with and without the slash, the slugs decoded. A term without a page
// here gets none.
func (im *importer) termRedirects(ctx context.Context) error {
	categories := map[string]wxr.Term{}
	for _, t := range im.scan.site.Terms {
		if t.Taxonomy == wxr.TaxonomyCategory {
			categories[t.Slug] = t
		}
	}
	for _, t := range im.scan.site.Terms {
		base, ok := wpTermBases[t.Taxonomy]
		id, brought := im.terms[termKey(t.Taxonomy, t.Slug)]
		if !ok || !brought {
			continue
		}
		ref, err := im.imp.TermByID(ctx, id)
		if err != nil {
			return err
		}
		if !ref.Public {
			continue
		}
		olds := []string{base + "/" + decodeSlug(t.Slug) + "/"}
		if t.Taxonomy == wxr.TaxonomyCategory && t.Parent != "" {
			path, seen := decodeSlug(t.Slug), map[string]bool{t.Slug: true}
			for p := t.Parent; p != "" && !seen[p]; p = categories[p].Parent {
				seen[p] = true
				path = decodeSlug(p) + "/" + path
			}
			olds = append(olds, base+"/"+path+"/")
		}
		if err := im.imp.Redirect(ctx, ref.Path, olds...); err != nil {
			return fmt.Errorf("the redirects of term %q: %w", t.Name, err)
		}
	}
	return nil
}

// decodeSlug - a WordPress slug decoded (a non-Latin one is kept
// percent-encoded there): the redirects match decoded paths.
func decodeSlug(wpSlug string) string {
	if s, err := url.PathUnescape(wpSlug); err == nil {
		return s
	}
	return wpSlug
}

// itemTerms - the terms of a post by its fields, in order, each once; the
// taxonomies the type has no field of are counted.
func (im *importer) itemTerms(ctx context.Context, t *target, it wxr.Item) (map[importkit.TermField][]int, error) {
	out := map[importkit.TermField][]int{}
	for _, term := range it.Terms {
		f, ok := t.terms[term.Taxonomy]
		if !ok {
			if term.Taxonomy != "post_format" {
				im.rep.OtherTaxonomies[term.Taxonomy]++
			}
			continue
		}
		id, err := im.term(ctx, term.Taxonomy, term.Slug, term.Name, "")
		if err != nil {
			return nil, err
		}
		ids := out[f]
		if (!f.Multiple && len(ids) > 0) || slices.Contains(ids, id) {
			continue
		}
		out[f] = append(ids, id)
	}
	return out, nil
}
