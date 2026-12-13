package importkit

import (
	"context"
	"flag"
	"io"
	"time"
)

// Exporter - a source's other way ("app export <source>"; Source.Export):
// the site's content written in the format the source reads, so that the
// import brings it back, or to another site.
type Exporter struct {
	// Summary - what it writes, a line or two for the usage of "app export".
	Summary string
	// New defines its flags on fs and returns the run the values parsed
	// into them configure: each run its own.
	New func(fs *flag.FlagSet) ExportRunner
	// Page - its page in the admin (ExportPagePath); nil - there is none.
	Page *ExportPage
}

// ExportsPath - the exports' pages in the admin: a source's is under it, by
// its name (ExportPagePath).
const ExportsPath = "/admin/config/export"

// ExportPagePath - the admin page of the export of the source name: what
// the module's menu item (manifestkit.AdminMenuItem.Path) leads to, a tab
// beside the import's (PagePath).
func ExportPagePath(name string) string { return ExportsPath + "/" + name }

// ExportPage - the page of an export in the admin (ExportPagePath;
// Exporter.Page) whose file is a table, the items of a content type in its
// rows: the core makes it of these - the type and which of its items, the
// columns to choose from with an example of each, the table to download.
// The texts are i18n.N sources, translated where shown.
type ExportPage struct {
	// Title - the page's title ("Export to CSV"); Description - what the
	// export is for, under the tabs.
	Title, Description string
	// Type, Only, Columns - the exporter's flags the page sets: the content
	// type (its machine name), which of its items (as ItemQuery.Only), the
	// columns - the names of their targets, comma-separated.
	Type, Only, Columns string
	// Read - the columns a table of the type's items may have. An error is
	// shown on the page (i18n.Errorf).
	Read func(ctx context.Context, exp Export, contentType string) (*ExportColumns, error)
	// Extension, MIME - the file's (".csv", "text/csv; charset=utf-8").
	Extension, MIME string
}

// ExportColumns - the columns of an export's table, as its page shows them.
type ExportColumns struct {
	// Columns - in the table's order.
	Columns []ExportColumn
	// ExampleOf - the title of the item the columns' examples are of; "" -
	// there are no items.
	ExampleOf string
}

// ExportColumn - a column of an export's table, as its page shows it.
type ExportColumn struct {
	// Target - where its cells come from, and where an import puts them
	// back; its label is in the context's language.
	Target Target
	// Name - the column's name in the table.
	Name string
	// Example - its cell of the item ExportColumns.ExampleOf, or of another
	// one, if that has nothing for it: ExampleOf - the other's title. ""
	// - there is no example.
	Example, ExampleOf string
	// Usual - the table has it unless asked otherwise; Always - it can't
	// be left out: the import knows the items by it.
	Usual, Always bool
}

// ExportRunner writes an export to w. After an error what it wrote isn't
// whole: the command drops it.
type ExportRunner func(ctx context.Context, exp Export, w io.Writer) error

// Export - one run of an export, the core's: it only reads.
type Export interface {
	// Source - the source's name.
	Source() string
	// Now - the export's time.
	Now() time.Time
	// Out - where what there is to tell about the export goes (not the
	// export itself: that is the runner's w). Write it in ctx's language
	// (i18n.T).
	Out() io.Writer
	// Progress tells how far the export is, a line at a time.
	Progress(line string)

	// ContentType - the content type of name; nil - none.
	ContentType(ctx context.Context, name string) (*ContentType, error)
	// Targets - where an import puts the values of ct's items, as
	// Import.Targets has them; those with Exports Items reads.
	Targets(ctx context.Context, ct *ContentType) ([]Target, error)
	// LeftOut - the fields of ct Items doesn't read, each with why.
	LeftOut(ctx context.Context, ct *ContentType) ([]LeftOut, error)
	// Count - how many items q asks for; its Targets don't matter.
	Count(ctx context.Context, q ItemQuery) (int, error)
	// Items gives fn the items q asks for one by one, the oldest first -
	// what an item names mostly comes before it. An error of fn's ends it.
	Items(ctx context.Context, q ItemQuery, fn func(ItemValues) error) error
}

// ItemQuery - the items an export reads.
type ItemQuery struct {
	Type *ContentType
	// Targets - the names of the targets whose values are read (Exports).
	Targets []string
	// Only - OnlyPublished, OnlyUnpublished; "" - all.
	Only string
	// Limit - only so many, those added last; 0 - all.
	Limit int
}

// What ItemQuery.Only may be.
const (
	OnlyPublished   = "published"
	OnlyUnpublished = "unpublished"
)

// ItemValues - an item as Import.SaveItem reads it: what it has for the
// targets asked for by Target.Name, several values - each its own. A
// target it has nothing for isn't here.
//
// They are written as the site's language does ("1200,5", "Yes") and so
// that another site understands them: terms by name, content by address,
// people by username, pictures and files by their whole web address.
type ItemValues struct {
	ID     int
	Values map[string][]string
}

// LeftOut - a field an export doesn't read: its label, why - in the
// context's language.
type LeftOut struct {
	Label, Why string
}
