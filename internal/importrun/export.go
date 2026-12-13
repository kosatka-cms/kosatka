package importrun

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// Exports from the admin (importkit.ExportPage): a table written straight
// to the person who asked for it, nothing is kept.

// ExportSource - the source name while its export has a page in the admin
// and its module is on.
func ExportSource(name string) (importkit.Source, bool) {
	src, ok := importkit.Lookup(name)
	return src, ok && src.Export != nil && src.Export.Page != nil && service.ModuleEnabled(src.Module)
}

// ExportTable - what the table of a type's items may have.
type ExportTable struct {
	importkit.ExportColumns
	// LeftOut - the fields it can't have.
	LeftOut []importkit.LeftOut
	// All, Published, Unpublished - how many items there are.
	All, Published, Unpublished int
}

// ExportChoice - the table a person asks for.
type ExportChoice struct {
	// Type - the content type; Only - which of its items
	// (importkit.ItemQuery.Only).
	Type, Only string
	// Columns - the names of the columns' targets; none - the usual ones.
	Columns []string
}

// openExport - an export of src: refused as its command is - while its
// module is off or the database waits for migrations.
func (r *Runs) openExport(ctx context.Context, src importkit.Source) (importkit.Export, error) {
	if err := r.cfg.Check(ctx, src); err != nil {
		return nil, err
	}
	return r.cfg.OpenExport(ctx, src)
}

// ExportTable reads what a table of the content type's items may have.
func (r *Runs) ExportTable(ctx context.Context, src importkit.Source, contentType string) (*ExportTable, error) {
	exp, err := r.openExport(ctx, src)
	if err != nil {
		return nil, err
	}
	// The source tells the person when there is no such type.
	columns, err := src.Export.Page.Read(ctx, exp, contentType)
	if err != nil {
		return nil, err
	}
	out := &ExportTable{ExportColumns: *columns}
	ct, err := exp.ContentType(ctx, contentType)
	if err != nil {
		return nil, err
	}
	if ct == nil {
		return nil, fmt.Errorf("the export %q: no content type %q", src.Name, contentType)
	}
	if out.LeftOut, err = exp.LeftOut(ctx, ct); err != nil {
		return nil, err
	}
	if out.All, err = exp.Count(ctx, importkit.ItemQuery{Type: ct}); err != nil {
		return nil, err
	}
	if out.Published, err = exp.Count(ctx, importkit.ItemQuery{Type: ct, Only: importkit.OnlyPublished}); err != nil {
		return nil, err
	}
	out.Unpublished = out.All - out.Published
	return out, nil
}

// Export writes the table c asks for to w. After an error what it wrote
// isn't whole.
func (r *Runs) Export(ctx context.Context, src importkit.Source, c ExportChoice, w io.Writer) error {
	exp, err := r.openExport(ctx, src)
	if err != nil {
		return err
	}
	page := src.Export.Page
	fs := flag.NewFlagSet(src.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	run := src.Export.New(fs)
	for _, f := range [][2]string{{page.Type, c.Type}, {page.Only, c.Only}, {page.Columns, strings.Join(c.Columns, ",")}} {
		if err := fs.Set(f[0], f[1]); err != nil {
			return fmt.Errorf("the flag -%s of the export %q: %w", f[0], src.Name, err)
		}
	}
	return run(ctx, exp, w)
}
