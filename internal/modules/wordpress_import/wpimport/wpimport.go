// Package wpimport - the WordPress source of imports ("app import
// wordpress"): a WordPress site from its export file (WXR: Tools → Export
// in WordPress's admin) - its authors, categories and tags, media, posts
// and pages with their comments. The posts' old addresses redirect to the
// new ones, the links to the old site's files lead to the files here. The
// core records what came (importkit): an import run again with a newer
// export brings only what is new.
package wpimport

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"os"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// SourceName - the source's name: "app import wordpress".
const SourceName = "wordpress"

// Options - what to import and where to.
type Options struct {
	// File - the export (WXR).
	File string
	// Uploads - a copy of the old site's uploads directory
	// (wp-content/uploads): the media are read from it. "" - downloaded
	// from the old site.
	Uploads string
	// PostType, PageType - the content types the posts and the pages
	// become ("article", "page" by default).
	PostType, PageType string
	// Categories, Tags - the vocabularies (by their slug) WordPress's
	// categories and tags become; created when missing ("category" and
	// "tag" by default).
	Categories, Tags string
	// Format - the text format of the posts' text (its machine name);
	// "" - FormatName, created when missing.
	Format string
}

// The import's defaults (Options).
const (
	DefaultPostType   = "article"
	DefaultPageType   = "page"
	DefaultCategories = "category"
	DefaultTags       = "tag"
	// FormatName - the text format an import creates for WordPress's HTML:
	// figures, tables, code, embeds, headings - what Basic HTML drops.
	FormatName = "wordpress_html"
)

// formatTags - FormatName's allowed tags.
const formatTags = "p br strong em b i u s del ins mark small sub sup a ul ol li dl dt dd blockquote q cite " +
	"h2 h3 h4 h5 h6 img figure figcaption table thead tbody tfoot tr th td pre code kbd hr iframe"

// The kinds of the records the import keeps (Import.Record).
const (
	kindUser    = "user"
	kindTerm    = "term"
	kindFile    = "file"
	kindNode    = "node"
	kindComment = "comment"
)

// Source - the source of imports of the module module.
func Source(module string) importkit.Source {
	return importkit.Source{
		Name:   SourceName,
		Module: module,
		Summary: `a WordPress site from its export (Tools → Export, "All content"):
its authors, categories and tags, media, posts and pages with their
comments; the old addresses redirect to the new ones.`,
		Args: "<export.xml>",
		New: func(fs *flag.FlagSet) importkit.Runner {
			var o Options
			fs.StringVar(&o.Uploads, "uploads", "", "a copy of the old site's wp-content/uploads to read the media from (else they are downloaded from the old site)")
			fs.StringVar(&o.PostType, "post-type", DefaultPostType, "the content type the posts become")
			fs.StringVar(&o.PageType, "page-type", DefaultPageType, "the content type the pages become")
			fs.StringVar(&o.Categories, "categories", DefaultCategories, "the vocabulary (its slug) of the categories; created when missing")
			fs.StringVar(&o.Tags, "tags", DefaultTags, "the vocabulary (its slug) of the tags; created when missing")
			fs.StringVar(&o.Format, "format", "", "the text format of the posts' text (its machine name); default: "+FormatName+", created when missing")
			return func(ctx context.Context, imp importkit.Import, args []string) error {
				if len(args) != 1 {
					return errors.New("one export file: app import wordpress [flags] <export.xml>")
				}
				o.File = args[0]
				_, err := Run(ctx, imp, o)
				return err
			}
		},
		Page: &importkit.Page{
			Title:       i18n.N("Import from WordPress"),
			Description: i18n.N("Brings a WordPress site from its export: authors, categories and tags, media, posts and pages with their comments; the old addresses redirect to the new ones. The media are downloaded from the old site, so it must be online."),
			File: &importkit.FileInput{
				Label:      i18n.N("Export file"),
				Help:       i18n.N("In WordPress's admin: Tools → Export, All content, Download Export File."),
				Extensions: []string{".xml"},
			},
			// Not -uploads, a directory of the server: the command's only.
			Options: []importkit.Option{
				{Flag: "post-type", Kind: importkit.OptionContentType, Label: i18n.N("Posts become"), Help: i18n.N("The content type of the posts.")},
				{Flag: "page-type", Kind: importkit.OptionContentType, Label: i18n.N("Pages become"), Help: i18n.N("The content type of the pages.")},
				{Flag: "categories", Kind: importkit.OptionVocabulary, Label: i18n.N("Categories go to"), Help: i18n.N("The vocabulary of the posts' categories.")},
				{Flag: "tags", Kind: importkit.OptionVocabulary, Label: i18n.N("Tags go to"), Help: i18n.N("The vocabulary of the posts' tags.")},
			},
		},
	}
}

// importer - one import's state.
type importer struct {
	imp  importkit.Import
	opts Options
	rep  *Report
	scan *scan
	// authors - WordPress's logins → the accounts here; authorIDs - the
	// authors' IDs there → their logins (comments name the ID).
	authors   map[string]int
	authorIDs map[int]string
	// terms - the terms here by termKey.
	terms map[string]int
	// vocabularies - the vocabularies by WordPress's taxonomy.
	vocabularies map[string]int
	types        map[string]*target
	format       *importkit.TextFormat
	media        *media
}

// Run imports the export opts.File through imp; the report (written to
// imp.Out() too) tells what came and what didn't. An error stops it: what
// was imported stays (each post with its comments whole) and a second
// run goes on.
func Run(ctx context.Context, imp importkit.Import, opts Options) (*Report, error) {
	if opts.PostType == "" {
		opts.PostType = DefaultPostType
	}
	if opts.PageType == "" {
		opts.PageType = DefaultPageType
	}
	if opts.Categories == "" {
		opts.Categories = DefaultCategories
	}
	if opts.Tags == "" {
		opts.Tags = DefaultTags
	}
	im := &importer{
		imp: imp, opts: opts, rep: newReport(imp.DryRun()),
		authors: map[string]int{}, authorIDs: map[int]string{}, terms: map[string]int{}, types: map[string]*target{},
		vocabularies: map[string]int{},
	}
	imp.Progress(i18n.T(ctx, "reading the export"))
	s, err := readScan(opts.File)
	if err != nil {
		return nil, err
	}
	im.scan = s
	im.rep.Site, im.rep.Title, im.rep.Version = s.siteURL, s.site.Title, s.site.Version
	im.rep.Download = opts.Uploads == ""
	if err := imp.Origin(ctx, s.siteURL); err != nil {
		return nil, err
	}
	defer im.rep.Write(ctx, imp.Out())
	im.media = newMedia(s, im.rep)
	if imp.DryRun() {
		return im.rep, im.dryRun(ctx)
	}
	steps := []struct {
		name string
		run  func(context.Context) error
	}{
		{i18n.N("text format"), im.prepareFormat},
		{i18n.N("content types"), im.prepareTypes},
		{i18n.N("authors"), im.importUsers},
		{i18n.N("categories and tags"), im.importTerms},
		{i18n.N("media"), im.importMedia},
		{i18n.N("posts and pages"), im.importItems},
	}
	for _, step := range steps {
		imp.Progress(i18n.T(ctx, step.name))
		if err := step.run(ctx); err != nil {
			return im.rep, fmt.Errorf("%s: %w", step.name, err)
		}
	}
	return im.rep, nil
}

// imported - the record here of the export's (kind, id) an earlier import
// brought.
func (im *importer) imported(kind, id string) (int, bool) { return im.imp.Imported(kind, id) }

// record keeps that the export's (kind, id) became target.
func (im *importer) record(ctx context.Context, kind, id string, target int) error {
	return im.imp.Record(ctx, kind, id, target)
}

// truncate - s cut to n characters.
func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// unescape - WordPress's text with its HTML entities read ("&amp;" - "&").
func unescape(s string) string { return strings.TrimSpace(html.UnescapeString(s)) }

// itoa - an ID as a record's source ID.
func itoa(id int) string { return strconv.Itoa(id) }

// openFile opens the export.
func openFile(name string) (*os.File, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("the export: %w", err)
	}
	return f, nil
}

// errRead - the export couldn't be read: the file isn't one, say.
func errRead(err error) error {
	if errors.Is(err, wxr.ErrNotWXR) {
		return fmt.Errorf("%w: %w", i18n.Errorf("The file isn't a WordPress export (WXR)."), err)
	}
	return fmt.Errorf("the export: %w", err)
}
