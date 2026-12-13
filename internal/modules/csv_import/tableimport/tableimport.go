// Package tableimport - the table source of imports ("app import csv"): the
// rows of a table saved as CSV become items of a content type, a column -
// a field of theirs; and back, "app export csv" (export.go): the items as a
// table the import reads. A row is known by its key, a column of codes: the
// same table again changes what differs, it doesn't add the items twice.
// The core reads the cells and saves the items (importkit.Import.SaveItem)
// by the rules of the site's own form.
package tableimport

import (
	"context"
	"errors"
	"flag"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// SourceName - the source's name: "app import csv".
const SourceName = "csv"

// Options - which items a table makes and how it is read.
type Options struct {
	// File - the table.
	File string
	// Type - the content type (its machine name) the rows become.
	Type string
	// Key - the column a row is known by; "" - the one of the addresses,
	// without it none: a row is known by all its cells.
	Key string
	// Map - "Column=target": where the columns go; the rest go where their
	// names say.
	Map []string
	// Name - the table's own name, when several with keys of their own
	// make items of one type.
	Name string
	// Failed - the file the rows not imported are written to; "" - none.
	Failed string
	// Encoding, Delimiter - how the table is read; "" - found out.
	Encoding, Delimiter string
	// Recreate - an item deleted on the site is added again.
	Recreate bool
	importkit.ItemOptions
}

// The kinds of the records the import keeps (Import.Record): a row by its
// key, by its cells.
const (
	kindRow  = "row"
	kindLine = "line"
)

// Source - the source of imports of the module module.
func Source(module string) importkit.Source {
	return importkit.Source{
		Name:   SourceName,
		Module: module,
		Summary: `the rows of a table saved as CSV (by Excel, Google Sheets, an accounting
system) as items of a content type; with -key the same table again updates
them.`,
		Args:   "<table.csv>",
		Page:   page(),
		Export: exporter(),
		New: func(fs *flag.FlagSet) importkit.Runner {
			var o Options
			var fields, noNewTerms bool
			fs.StringVar(&o.Type, "type", "", "the content type the rows become (its machine name)")
			fs.BoolVar(&fields, "fields", false, "list where the columns may go in -type, and stop")
			fs.StringVar(&o.Key, "key", "", "the column a row is known by (a code): the next import of it updates the item; default: the column of the addresses, if there is one")
			fs.Func("map", "`Column=target` - where a column goes (repeat for each); \"Column=\" - nowhere; the rest go where their names say", func(s string) error {
				o.Map = append(o.Map, s)
				return nil
			})
			fs.BoolVar(&o.Publish, "publish", false, "publish the new items (else they wait unpublished)")
			fs.BoolVar(&o.ClearEmpty, "clear-empty", false, "an empty cell empties the field (else it changes nothing)")
			fs.BoolVar(&noNewTerms, "no-new-terms", false, "a term that isn't there is an error (else it is added)")
			fs.BoolVar(&o.MonthFirst, "month-first", false, "01/02/2027 is January 2")
			fs.StringVar(&o.Separator, "separator", ",", "what separates several values in a cell; \"\" - a cell is one value")
			fs.StringVar(&o.Failed, "failed", "", "the `file` (CSV) the rows not imported are written to, each with why")
			fs.StringVar(&o.Encoding, "encoding", "", "the table's encoding (windows-1251); default: found out")
			fs.StringVar(&o.Delimiter, "delimiter", "", "the sign between the cells, \"tab\" for a tab; default: found out")
			fs.StringVar(&o.Name, "name", "", "the table's own name: for several tables of one type whose keys are the same codes of different things")
			fs.BoolVar(&o.Recreate, "recreate", false, "add again the items deleted on the site (else they stay deleted)")
			return func(ctx context.Context, imp importkit.Import, args []string) error {
				o.Type, o.NewTerms = strings.TrimSpace(o.Type), !noNewTerms
				if o.Type == "" {
					return errors.New("which content type? app import csv -type <type> <table.csv>")
				}
				if fields {
					return writeFields(ctx, imp, imp.Out(), o.Type, func(importkit.Target) bool { return true })
				}
				if len(args) != 1 {
					return errors.New("one table: app import csv [flags] <table.csv> (the flags go before it)")
				}
				o.File = args[0]
				_, err := Run(ctx, imp, o)
				return err
			}
		},
	}
}

// site - what an import and an export know of the site's content types.
type site interface {
	ContentType(ctx context.Context, name string) (*importkit.ContentType, error)
	Targets(ctx context.Context, ct *importkit.ContentType) ([]importkit.Target, error)
}

// contentType - the type named name and where its items' values go.
func contentType(ctx context.Context, s site, name string) (*importkit.ContentType, []importkit.Target, error) {
	ct, err := s.ContentType(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	if ct == nil {
		return nil, nil, i18n.Errorf("There is no content type \"@name\".", "@name", name)
	}
	targets, err := s.Targets(ctx, ct)
	return ct, targets, err
}
