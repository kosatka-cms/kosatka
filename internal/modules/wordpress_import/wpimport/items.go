package wpimport

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpcontent"
	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// importedStatuses - the statuses of the posts imported; the others
// (trash, auto-draft, inherit…) are counted.
var importedStatuses = map[string]bool{"publish": true, "future": true, "draft": true, "pending": true, "private": true}

// itemKind - what an item of the export becomes: "post", "page", or ""
// (not imported: counted by its type, the media - read before).
func itemKind(it wxr.Item) string {
	switch it.Type {
	case "post", "page":
		return it.Type
	}
	return ""
}

// importItems reads the export again for its posts and pages: each, with
// its comments, in a transaction of its own. A post brought earlier gets
// its new comments.
func (im *importer) importItems(ctx context.Context) error {
	f, err := openFile(im.opts.File)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	n := 0
	_, err = wxr.Read(f, func(it wxr.Item) error {
		kind := itemKind(it)
		if kind == "" {
			if it.Type != "attachment" {
				im.rep.OtherTypes[it.Type]++
			}
			return nil
		}
		if !importedStatuses[it.Status] {
			im.rep.OtherStatuses[it.Status]++
			return nil
		}
		if n++; n%50 == 0 {
			im.imp.Progress(i18n.T(ctx, "posts and pages: @count", "@count", n))
		}
		return im.imp.Tx(ctx, func(ctx context.Context) error {
			if nid, ok := im.imported(kindNode, itoa(it.ID)); ok {
				im.rep.Earlier++
				return im.importComments(ctx, nid, it)
			}
			if err := im.importItem(ctx, im.types[kind], it); err != nil {
				return fmt.Errorf("%s %d %q: %w", it.Type, it.ID, it.Title, err)
			}
			return nil
		})
	})
	if err != nil {
		return errRead(err)
	}
	return nil
}

// importItem brings a post or a page: the content, its text, picture,
// terms, SEO title and description, the redirects from its old address,
// its comments.
func (im *importer) importItem(ctx context.Context, t *target, it wxr.Item) error {
	title := truncate(unescape(it.Title), 255)
	if title == "" {
		title = fmt.Sprintf("%s %d", it.Type, it.ID)
	}
	created := it.Date
	if created.IsZero() {
		created = it.Modified
	}
	n := importkit.Node{
		Type: t.ct, Title: title, PathTitle: decodeSlug(it.Name),
		Sticky: it.Sticky, Author: im.author(it.Creator),
		Created: created, Updated: it.Modified,
		Body: im.text(it), BodyFormat: im.format,
	}
	comments := importableComments(it)
	n.CommentMode = importkit.CommentModeOpen
	if it.CommentStatus != "open" {
		n.CommentMode = importkit.CommentModeClosed
		if len(comments) == 0 {
			n.CommentMode = t.ct.CommentMode
			if n.CommentMode == importkit.CommentModeOpen {
				n.CommentMode = importkit.CommentModeHidden
			}
		}
	}
	switch it.Status {
	case "publish":
		n.Published = true
	case "future":
		if !created.IsZero() && created.After(im.imp.Now()) {
			n.PublishOn = &created
			im.rep.Scheduled++
		} else {
			n.Published = true
		}
	default:
		im.rep.Drafts++
	}
	if t.ct.Image != 0 {
		if f, ok := im.media.files[parseID(it.MetaValue("_thumbnail_id"))]; ok {
			n.Image = f.ID
		}
	}
	terms, err := im.itemTerms(ctx, t, it)
	if err != nil {
		return err
	}
	n.Terms = terms
	n.SEOTitle, n.SEODescription = seo(it)
	nid, path, err := im.imp.CreateNode(ctx, n)
	if err != nil {
		return err
	}
	if err := im.redirects(ctx, it.Link, path); err != nil {
		return err
	}
	if err := im.record(ctx, kindNode, itoa(it.ID), nid); err != nil {
		return err
	}
	if it.Type == "page" {
		im.rep.Pages++
	} else {
		im.rep.Posts++
	}
	return im.importComments(ctx, nid, it)
}

// text - a post's text: WordPress's HTML (its paragraphs, shortcodes,
// blocks) made plain HTML, the old site's addresses made the site's (the
// core sanitizes it by the text format).
func (im *importer) text(it wxr.Item) string {
	res := wpcontent.Post(it.Content, wpcontent.Options{Gallery: im.media.gallery(it.ID)})
	for name, n := range res.Shortcodes {
		im.rep.Shortcodes[name] += n
	}
	for name, n := range res.DynamicBlocks {
		im.rep.DynamicBlocks[name] += n
	}
	return wpcontent.Rewrite(res.HTML, im.media.rewrite)
}

// seo - a post's SEO title and description: Yoast SEO's or Rank Math's
// (not their templates: "%%title%%…" - the site has its own), the excerpt
// for the description without them.
func seo(it wxr.Item) (title, description string) {
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(it.MetaValue(k)); v != "" && !strings.Contains(v, "%") {
				return html.UnescapeString(v)
			}
		}
		return ""
	}
	title = pick("_yoast_wpseo_title", "rank_math_title")
	description = pick("_yoast_wpseo_metadesc", "rank_math_description")
	if description == "" {
		description = html.UnescapeString(htmlsanitize.StripToText(it.Excerpt))
	}
	return title, description
}

// redirects adds the redirects from a post's old address (link: its
// path) to its new one, path.
func (im *importer) redirects(ctx context.Context, link, path string) error {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.RawQuery != "" {
		// A plain permalink (?p=…): no path to redirect.
		return nil
	}
	return im.imp.Redirect(ctx, path, u.Path)
}

// importableComments - a post's comments the import brings (not the
// pingbacks and the trackbacks, not the spam and the trash), oldest
// first: a reply after its parent.
func importableComments(it wxr.Item) []wxr.Comment {
	var out []wxr.Comment
	for _, c := range it.Comments {
		if c.IsComment() && (c.Approved == "1" || c.Approved == "0") {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b wxr.Comment) int { return a.ID - b.ID })
	return out
}

// importComments brings a post's comments not brought yet onto the
// content nodeID: an author's by their account, a guest's by the guest's
// name; a reply under its parent (one that isn't brought - at the root).
func (im *importer) importComments(ctx context.Context, nodeID int, it wxr.Item) error {
	for _, c := range it.Comments {
		switch {
		case !c.IsComment():
			im.rep.Pingbacks++
		case c.Approved != "1" && c.Approved != "0":
			im.rep.SpamComments++
		}
	}
	ids := map[int]int{}
	for _, c := range importableComments(it) {
		if id, ok := im.imported(kindComment, itoa(c.ID)); ok {
			ids[c.ID] = id
			continue
		}
		comment := importkit.Comment{
			Node:    nodeID,
			Body:    wpcontent.Rewrite(wpcontent.Comment(c.Content), im.media.rewrite),
			Pending: c.Approved == "0",
			Created: c.Date,
		}
		if p, ok := ids[c.Parent]; ok && c.Parent != 0 {
			comment.Parent = p
		}
		if login, ok := im.authorIDs[c.UserID]; ok && c.UserID != 0 {
			comment.Author = im.authors[login]
		}
		if comment.Author == 0 {
			comment.AuthorName = unescape(c.Author)
		}
		id, err := im.imp.CreateComment(ctx, comment)
		if err != nil {
			return fmt.Errorf("comment %d: %w", c.ID, err)
		}
		if id == 0 {
			continue
		}
		ids[c.ID] = id
		im.rep.Comments++
		if comment.Pending {
			im.rep.PendingComments++
		}
		if err := im.record(ctx, kindComment, itoa(c.ID), id); err != nil {
			return err
		}
	}
	return nil
}
