package tableimport

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/table"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// exportSeparator - between several values in a cell: what an import takes
// unless told otherwise.
const exportSeparator = ","

// allColumns - ExportOptions.Columns: every column there may be.
const allColumns = "all"

// ExportOptions - which items a table has and what of them.
type ExportOptions struct {
	// Type - the content type (its machine name).
	Type string
	// Only - importkit.OnlyPublished, OnlyUnpublished; "" - all.
	Only string
	// Columns - the targets of the columns, comma-separated; "" - the usual
	// ones (usual), "all" - every one. The address is always there.
	Columns string
	// Limit - only so many of the items, those added last; 0 - all.
	Limit int
}

// exporter - the source's other way: "app export csv".
func exporter() *importkit.Exporter {
	return &importkit.Exporter{
		Summary: `the items of a content type as a table (CSV), each a row, that "app import
csv" reads as it is: corrected, it changes the items - known by their
addresses; on another site it adds them.`,
		New: func(fs *flag.FlagSet) importkit.ExportRunner {
			var o ExportOptions
			var fields bool
			fs.StringVar(&o.Type, "type", "", "the content type (its machine name)")
			fs.BoolVar(&fields, "fields", false, "list the columns a table of -type may have, and stop")
			fs.StringVar(&o.Columns, "columns", "", "the columns, comma-separated (title,field_price), or \"all\"; default: all but the author, the front page, the top of lists and the SEO")
			fs.StringVar(&o.Only, "only", "", "\"published\" or \"unpublished\" items; default: all")
			fs.IntVar(&o.Limit, "limit", 0, "only so many of the items, those added last")
			return func(ctx context.Context, exp importkit.Export, w io.Writer) error {
				if o.Type = strings.TrimSpace(o.Type); o.Type == "" {
					return errors.New("which content type? app export csv -type <type> <table.csv>")
				}
				if fields {
					return writeFields(ctx, exp, w, o.Type, func(t importkit.Target) bool { return t.Exports })
				}
				return Export(ctx, exp, o, w)
			}
		},
		Page: exportPage(),
	}
}

// Export writes the items opts asks for to w as a table: the columns named
// as the site names the fields, in its language, the cells as its people
// write them.
func Export(ctx context.Context, exp importkit.Export, opts ExportOptions, w io.Writer) error {
	// What is told is in ctx's language, the table - in the site's.
	told, ctx := ctx, i18n.WithLang(ctx, i18n.Default())
	switch opts.Only {
	case "", importkit.OnlyPublished, importkit.OnlyUnpublished:
	default:
		return i18n.Errorf("\"@value\" is neither \"published\" nor \"unpublished\".", "@value", opts.Only)
	}
	ct, targets, err := contentType(ctx, exp, opts.Type)
	if err != nil {
		return err
	}
	m, err := siteMatcher(ctx, exp, ct, targets)
	if err != nil {
		return err
	}
	columns, err := exportColumns(targets, opts.Columns)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	out.Comma = spreadsheetDelimiter(i18n.Default())
	// The mark tells a spreadsheet it is UTF-8.
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	if err := out.Write(guarded(m.columnNames(columns))); err != nil {
		return err
	}
	names := make([]string, len(columns))
	for i, t := range columns {
		names[i] = t.Name
	}
	rows := 0
	err = exp.Items(ctx, importkit.ItemQuery{Type: ct, Targets: names, Only: opts.Only, Limit: opts.Limit}, func(it importkit.ItemValues) error {
		cells := make([]string, len(columns))
		for i, t := range columns {
			cells[i] = exportCell(t, it.Values[t.Name])
		}
		if rows++; rows%progressEvery == 0 {
			exp.Progress(i18n.T(told, "rows: @count", "@count", rows))
		}
		return out.Write(guarded(cells))
	})
	if err != nil {
		return err
	}
	if out.Flush(); out.Error() != nil {
		return out.Error()
	}
	return tellExport(told, exp, ct, rows, len(columns))
}

// exportCell - the cell of the column t with the values (not guarded).
func exportCell(t importkit.Target, values []string) string {
	switch {
	case t.Multiple:
		return importkit.JoinValues(values, exportSeparator)
	case len(values) > 0:
		return values[0]
	}
	return ""
}

// tellExport tells what the table has and what it hasn't.
func tellExport(ctx context.Context, exp importkit.Export, ct *importkit.ContentType, rows, columns int) error {
	left, err := exp.LeftOut(ctx, ct)
	if err != nil {
		return err
	}
	text := i18n.T(ctx, "Rows: @rows, columns: @columns.", "@rows", rows, "@columns", columns) + "\n"
	for _, f := range left {
		text += i18n.T(ctx, "Not in the table: \"@field\" (@why).", "@field", f.Label, "@why", f.Why) + "\n"
	}
	_, err = io.WriteString(exp.Out(), text)
	return err
}

// usual - whether a table has the target's column unless asked otherwise:
// what is seldom corrected in a table, or names people another site hasn't,
// is left out.
func usual(t importkit.Target) bool {
	switch t.Name {
	case importkit.TargetAuthor, importkit.TargetPromote, importkit.TargetSticky, importkit.TargetSEOTitle, importkit.TargetSEODescription:
		return false
	}
	return true
}

// exportColumns - the targets of the table's columns, in their own order:
// those asked for (ExportOptions.Columns) and the address.
func exportColumns(targets []importkit.Target, asked string) ([]importkit.Target, error) {
	targets = slices.DeleteFunc(slices.Clone(targets), func(t importkit.Target) bool { return !t.Exports })
	var names []string
	for name := range strings.SplitSeq(asked, ",") {
		if name = strings.TrimSpace(name); name == "" || name == allColumns {
			continue
		}
		if !slices.ContainsFunc(targets, func(t importkit.Target) bool { return t.Name == name }) {
			return nil, i18n.Errorf("There is no column \"@name\". There are: @names.", "@name", name, "@names", targetNames(targets))
		}
		names = append(names, name)
	}
	return slices.DeleteFunc(targets, func(t importkit.Target) bool {
		switch {
		case t.Name == importkit.TargetPath, strings.TrimSpace(asked) == allColumns:
			return false
		case len(names) == 0:
			return !usual(t)
		}
		return !slices.Contains(names, t.Name)
	}), nil
}

// columnNames - the names of the columns that go to the targets: their
// labels, or the targets' own names where a label means another target or
// two columns would have one name.
func (m *matcher) columnNames(targets []importkit.Target) []string {
	names := make([]string, len(targets))
	count := map[string]int{}
	for i, t := range targets {
		names[i] = strings.Join(strings.Fields(t.Label), " ")
		if found := m.find(names[i]); found == nil || found.Name != t.Name {
			names[i] = t.Name
		}
		count[fold(names[i])]++
	}
	for i, t := range targets {
		if count[fold(names[i])] > 1 {
			names[i] = t.Name
		}
	}
	return names
}

// guarded - the cells as a table has them (table.Guard).
func guarded(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = table.Guard(cell)
	}
	return out
}

// writeFields lists the targets of the type's items that is says yes to:
// where the columns of a table go, or what they may be ("-fields").
func writeFields(ctx context.Context, s site, w io.Writer, typ string, is func(importkit.Target) bool) error {
	_, targets, err := contentType(ctx, s, typ)
	if err != nil {
		return err
	}
	targets = slices.DeleteFunc(slices.Clone(targets), func(t importkit.Target) bool { return !is(t) })
	width := 0
	for _, t := range targets {
		width = max(width, len(t.Name))
	}
	for _, t := range targets {
		notes := []string{t.Kind}
		if t.Required {
			notes = append(notes, i18n.T(ctx, "required"))
		}
		if t.Multiple {
			notes = append(notes, i18n.T(ctx, "several values"))
		}
		if len(t.Choices) > 0 {
			notes = append(notes, i18n.T(ctx, "one of: @choices", "@choices", strings.Join(t.Choices, ", ")))
		}
		if _, err := fmt.Fprintf(w, "  %-*s  %s (%s)\n", width, t.Name, t.Label, strings.Join(notes, "; ")); err != nil {
			return err
		}
	}
	return nil
}
