package wpimport

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpcontent"
	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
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
				im.rep.Missing = append(im.rep.Missing, a.url+": not in the uploads directory")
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
		return errNotWXR(im.opts.File, err)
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

// Write writes the report for a person.
func (r *Report) Write(w io.Writer) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	verb := "imported"
	if r.DryRun {
		verb = "would import"
		p("Dry run: nothing was changed.")
	}
	title := r.Site
	if r.Title != "" {
		title = r.Title + " (" + r.Site + ")"
	}
	p("WordPress site %s (WXR %s)", title, orDash(r.Version))
	if r.DryRun {
		p("  authors: %d", r.Users)
	} else {
		p("  authors: %d accounts created, %d matched by email", r.Users, r.UsersMatched)
	}
	p("  categories and tags: %d", r.Terms)
	p("  media: %d %s of %d, %d missing", r.Files, verb, r.Media, len(r.Missing))
	p("  posts: %d, pages: %d (%d unpublished, %d scheduled)", r.Posts, r.Pages, r.Drafts, r.Scheduled)
	p("  comments: %d (%d waiting for approval); not imported: %d spam or trash, %d pingbacks and trackbacks",
		r.Comments, r.PendingComments, r.SpamComments, r.Pingbacks)
	if r.Earlier > 0 {
		p("  brought by an earlier import, left as it is: %d", r.Earlier)
	}
	if r.Format != "" {
		how := "used"
		if r.FormatCreated {
			how = "created"
		}
		p("  text format: %s (%s)", r.Format, how)
	}
	if len(r.FormatAdded) > 0 {
		p("  the body of %s takes the text format now", strings.Join(r.FormatAdded, ", "))
	}
	for _, c := range r.Created {
		p("  created: %s", c)
	}
	counts := func(label string, m map[string]int) {
		if len(m) == 0 {
			return
		}
		var parts []string
		for _, name := range wpcontent.Names(m) {
			parts = append(parts, fmt.Sprintf("%s (%d)", orDash(name), m[name]))
		}
		p("  %s: %s", label, strings.Join(parts, ", "))
	}
	counts("not imported, post types", r.OtherTypes)
	counts("not imported, statuses", r.OtherStatuses)
	counts("not imported, taxonomies", r.OtherTaxonomies)
	counts("plugins' shortcodes left in the text", r.Shortcodes)
	counts("blocks without HTML, dropped", r.DynamicBlocks)
	if len(r.Missing) > 0 {
		p("  missing media (the text keeps their old address):")
		missing := slices.Clone(r.Missing)
		const shown = 20
		for i, m := range missing {
			if i == shown {
				p("    … and %d more", len(missing)-shown)
				break
			}
			p("    %s", m)
		}
	}
	if !r.DryRun && r.Users > 0 {
		p("  the authors sign in by resetting their password")
	}
}

// orDash - s, or "-" when empty.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
