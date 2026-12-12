package wpimport

import (
	"context"
	"fmt"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// target - a content type the posts or the pages become, and its
// taxonomy fields by WordPress's taxonomy.
type target struct {
	ct    *importkit.ContentType
	terms map[string]importkit.TermField
}

// kinds - what the export's items become, in the report's order.
var kinds = []string{"post", "page"}

// loadTypes reads the content types the posts and the pages become; each
// needs a body.
func (im *importer) loadTypes(ctx context.Context) error {
	for _, kind := range kinds {
		name := im.opts.PostType
		if kind == "page" {
			name = im.opts.PageType
		}
		ct, err := im.imp.ContentType(ctx, name)
		if err != nil {
			return err
		}
		if ct == nil {
			return i18n.Errorf("The site has no content type \"@name\" for the posts or the pages.", "@name", name)
		}
		if ct.Body == 0 {
			return i18n.Errorf("The content type \"@name\" has no body: a text field shown as the body.", "@name", name)
		}
		im.types[kind] = &target{ct: ct, terms: map[string]importkit.TermField{}}
	}
	return nil
}

// prepareFormat finds the text format of the posts' text, or creates
// FormatName: WordPress's tags, edited as HTML.
func (im *importer) prepareFormat(ctx context.Context) error {
	name := im.opts.Format
	if name == "" {
		name = FormatName
	}
	tf, err := im.imp.TextFormat(ctx, name)
	if err != nil {
		return err
	}
	if tf == nil {
		if im.opts.Format != "" {
			return i18n.Errorf("The site has no text format \"@name\".", "@name", name)
		}
		// After Basic HTML: a form offers the new texts Basic HTML still.
		tf, err = im.imp.CreateTextFormat(ctx, importkit.NewTextFormat{Name: name, Label: "WordPress HTML", Tags: formatTags, Weight: 5})
		if err != nil {
			return err
		}
		im.rep.FormatCreated = true
	}
	im.format, im.rep.Format = tf, name
	return nil
}

// prepareTypes reads the content types and lets their body take the
// text format (an imported text edited stays in it), and finds or adds
// the posts' vocabularies and fields of the categories and the tags.
func (im *importer) prepareTypes(ctx context.Context) error {
	if err := im.loadTypes(ctx); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		ct := im.types[kind].ct
		if seen[ct.Name] {
			// The posts' and the pages' type is the same.
			continue
		}
		seen[ct.Name] = true
		added, err := im.imp.AllowTextFormat(ctx, ct, im.format.ID)
		if err != nil {
			return err
		}
		if added {
			im.rep.FormatAdded = append(im.rep.FormatAdded, ct.Name)
		}
	}
	post := im.types["post"]
	for _, v := range []struct {
		taxonomy, slug, name, field, widget string
	}{
		{wxr.TaxonomyCategory, im.opts.Categories, "Categories", "field_categories", importkit.WidgetCheckboxes},
		{wxr.TaxonomyTag, im.opts.Tags, "Tags", "field_tags", importkit.WidgetAutocomplete},
	} {
		vid, created, err := im.imp.Vocabulary(ctx, v.slug, v.name)
		if err != nil {
			return err
		}
		if created {
			im.rep.Created = append(im.rep.Created, i18n.T(ctx, "the vocabulary @name (@slug)", "@name", v.name, "@slug", v.slug))
		}
		im.vocabularies[v.taxonomy] = vid
		tf, created, err := im.imp.TermField(ctx, post.ct, vid, importkit.FieldSpec{Name: v.field, Label: v.name, Widget: v.widget})
		if err != nil {
			return fmt.Errorf("the %s field: %w", v.name, err)
		}
		if created {
			im.rep.Created = append(im.rep.Created, i18n.T(ctx, "the field @name of @type", "@name", v.name, "@type", post.ct.Name))
		}
		post.terms[v.taxonomy] = tf
	}
	return nil
}
