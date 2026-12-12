package wpimport

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpcontent"
	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Report - what an import brought and what it didn't.
type Report struct {
	DryRun bool
	// Site, Title, Version - the old site's address and title, the
	// export's format version (WXR).
	Site, Title, Version string
	// Users - the authors' accounts created; UsersMatched - the authors
	// with an account here already (by email).
	Users, UsersMatched int
	Terms               int
	// Media - the export's files; Files - those brought; Missing - those
	// that couldn't be had, with why.
	Media, Files int
	Missing      []string
	// Download - the files come from the old site: a dry run doesn't know
	// which are missing.
	Download     bool
	Posts, Pages int
	// Drafts, Scheduled - the posts and pages imported unpublished: drafts
	// (and pending, private), those to publish later.
	Drafts, Scheduled int
	Comments          int
	// PendingComments - those waiting for approval; SpamComments - the
	// spam and the trash, not brought; Pingbacks - neither.
	PendingComments, SpamComments, Pingbacks int
	// Earlier - what earlier imports brought, left as it is.
	Earlier int
	// OtherTypes, OtherStatuses, OtherTaxonomies - what wasn't brought: the
	// items of other post types (a plugin's, the menus'…), of other
	// statuses (trash…), the terms of other taxonomies.
	OtherTypes, OtherStatuses, OtherTaxonomies map[string]int
	// Shortcodes, DynamicBlocks - the plugins' shortcodes left in the text
	// and the blocks dropped (no HTML of their own).
	Shortcodes, DynamicBlocks map[string]int
	// Format - the text format of the text; FormatCreated - created by the
	// import; FormatAdded - the content types whose body got it.
	Format        string
	FormatCreated bool
	FormatAdded   []string
	// Created - the vocabularies and fields the import added.
	Created []string
}

// newReport - an empty report.
func newReport(dryRun bool) *Report {
	return &Report{
		DryRun: dryRun, OtherTypes: map[string]int{}, OtherStatuses: map[string]int{}, OtherTaxonomies: map[string]int{},
		Shortcodes: map[string]int{}, DynamicBlocks: map[string]int{},
	}
}

// dryRun reads the export as an import would and counts what it would
// bring, changing nothing.
func (im *importer) dryRun(ctx context.Context) error {
	if err := im.loadTypes(ctx); err != nil {
		return err
	}
	for _, a := range im.scan.site.Authors {
		if _, ok := im.imported(kindUser, strings.TrimSpace(a.Login)); ok {
			im.rep.Earlier++
		} else {
			im.rep.Users++
		}
	}
	for _, id := range im.scan.order {
		a := im.scan.attachments[id]
		if _, ok := im.imported(kindFile, itoa(id)); ok {
			im.rep.Earlier++
			continue
		}
		if im.opts.Uploads != "" {
			rel, ok := importkit.SafePath(a.rel)
			var err error
			if ok {
				_, err = os.Stat(filepath.Join(im.opts.Uploads, filepath.FromSlash(rel)))
			}
			if !ok || err != nil {
				im.rep.Missing = append(im.rep.Missing, a.url+": "+reason(ctx, errNotInUploads))
				continue
			}
		}
		im.rep.Files++
	}
	f, err := openFile(im.opts.File)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = wxr.Read(f, func(it wxr.Item) error {
		kind := itemKind(it)
		switch {
		case kind == "":
			if it.Type != "attachment" {
				im.rep.OtherTypes[it.Type]++
			}
			return nil
		case !importedStatuses[it.Status]:
			im.rep.OtherStatuses[it.Status]++
			return nil
		}
		if _, ok := im.imported(kindNode, itoa(it.ID)); ok {
			im.rep.Earlier++
		} else {
			res := wpcontent.Post(it.Content, wpcontent.Options{})
			for name, n := range res.Shortcodes {
				im.rep.Shortcodes[name] += n
			}
			for name, n := range res.DynamicBlocks {
				im.rep.DynamicBlocks[name] += n
			}
			if kind == "page" {
				im.rep.Pages++
			} else {
				im.rep.Posts++
			}
			switch {
			case it.Status == "future" && it.Date.After(im.imp.Now()):
				im.rep.Scheduled++
			case it.Status != "publish" && it.Status != "future":
				im.rep.Drafts++
			}
		}
		for _, c := range it.Comments {
			switch {
			case !c.IsComment():
				im.rep.Pingbacks++
			case c.Approved != "1" && c.Approved != "0":
				im.rep.SpamComments++
			default:
				if _, ok := im.imported(kindComment, itoa(c.ID)); !ok {
					im.rep.Comments++
					if c.Approved == "0" {
						im.rep.PendingComments++
					}
				}
			}
		}
		for _, t := range it.Terms {
			if t.Taxonomy != wxr.TaxonomyCategory && t.Taxonomy != wxr.TaxonomyTag && t.Taxonomy != "post_format" {
				im.rep.OtherTaxonomies[t.Taxonomy]++
			}
		}
		return nil
	})
	if err != nil {
		return errRead(err)
	}
	for _, t := range im.scan.site.Terms {
		if t.Taxonomy == wxr.TaxonomyCategory || t.Taxonomy == wxr.TaxonomyTag {
			if _, ok := im.imported(kindTerm, termKey(t.Taxonomy, t.Slug)); !ok {
				im.rep.Terms++
			}
		}
	}
	return nil
}

// maxMissing - how many of the missing files Write lists.
const maxMissing = 20

// Write writes the report for a person, in ctx's language.
func (r *Report) Write(ctx context.Context, w io.Writer) {
	line := func(indent, text string) { _, _ = fmt.Fprintln(w, indent+text) }
	p := func(text string) { line("  ", text) }
	if r.DryRun {
		line("", i18n.T(ctx, "Dry run: nothing was changed."))
	}
	site := r.Site
	if r.Title != "" {
		site = r.Title + " (" + r.Site + ")"
	}
	line("", i18n.T(ctx, "WordPress site @site (WXR @version)", "@site", site, "@version", orDash(r.Version)))
	if r.DryRun {
		p(i18n.T(ctx, "authors: @count", "@count", r.Users))
	} else {
		p(i18n.T(ctx, "authors: created @created, matched by email @matched", "@created", r.Users, "@matched", r.UsersMatched))
	}
	p(i18n.T(ctx, "categories and tags: @count", "@count", r.Terms))
	if r.DryRun && r.Download {
		p(i18n.T(ctx, "media: @count of @total, to be downloaded from the old site", "@count", r.Files, "@total", r.Media))
	} else {
		p(i18n.T(ctx, "media: @count of @total, missing @missing", "@count", r.Files, "@total", r.Media, "@missing", len(r.Missing)))
	}
	p(i18n.T(ctx, "posts: @posts, pages: @pages (unpublished @unpublished, scheduled @scheduled)",
		"@posts", r.Posts, "@pages", r.Pages, "@unpublished", r.Drafts, "@scheduled", r.Scheduled))
	p(i18n.T(ctx, "comments: @count (waiting for approval @pending); not imported: spam and trash @spam, pingbacks and trackbacks @pingbacks",
		"@count", r.Comments, "@pending", r.PendingComments, "@spam", r.SpamComments, "@pingbacks", r.Pingbacks))
	if r.Earlier > 0 {
		p(i18n.T(ctx, "brought by an earlier import, left as it is: @count", "@count", r.Earlier))
	}
	switch {
	case r.Format == "":
	case r.FormatCreated:
		p(i18n.T(ctx, "text format: @name (created)", "@name", r.Format))
	default:
		p(i18n.T(ctx, "text format: @name", "@name", r.Format))
	}
	if len(r.FormatAdded) > 0 {
		p(i18n.T(ctx, "the body of @types takes the text format now", "@types", strings.Join(r.FormatAdded, ", ")))
	}
	for _, c := range r.Created {
		p(i18n.T(ctx, "created: @what", "@what", c))
	}
	for _, c := range []struct {
		source string
		counts map[string]int
	}{
		{i18n.N("not imported, post types: @list"), r.OtherTypes},
		{i18n.N("not imported, statuses: @list"), r.OtherStatuses},
		{i18n.N("not imported, taxonomies: @list"), r.OtherTaxonomies},
		{i18n.N("plugins' shortcodes left in the text: @list"), r.Shortcodes},
		{i18n.N("blocks without HTML, dropped: @list"), r.DynamicBlocks},
	} {
		if len(c.counts) > 0 {
			p(i18n.T(ctx, c.source, "@list", countsList(c.counts)))
		}
	}
	if len(r.Missing) > 0 {
		p(i18n.T(ctx, "missing media (the text keeps their old address):"))
		for _, m := range r.Missing[:min(len(r.Missing), maxMissing)] {
			line("    ", m)
		}
		if more := len(r.Missing) - maxMissing; more > 0 {
			line("    ", i18n.T(ctx, "… and @count more", "@count", more))
		}
	}
	if !r.DryRun && r.Users > 0 {
		p(i18n.T(ctx, "the authors sign in by resetting their password"))
	}
}

// countsList - "name (count), …", by name.
func countsList(counts map[string]int) string {
	var parts []string
	for _, name := range wpcontent.Names(counts) {
		parts = append(parts, fmt.Sprintf("%s (%d)", orDash(name), counts[name]))
	}
	return strings.Join(parts, ", ")
}

// orDash - s, or "-" when empty.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
