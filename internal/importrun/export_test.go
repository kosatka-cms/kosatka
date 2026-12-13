package importrun

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// zzExport - a site with three published items of the type "event" and one
// that isn't.
type zzExport struct{ importkit.Export }

func (zzExport) ContentType(_ context.Context, name string) (*importkit.ContentType, error) {
	if name != "event" {
		return nil, nil
	}
	return &importkit.ContentType{Name: name}, nil
}

func (zzExport) Count(_ context.Context, q importkit.ItemQuery) (int, error) {
	if q.Only == importkit.OnlyPublished {
		return 3, nil
	}
	return 4, nil
}

func (zzExport) LeftOut(context.Context, *importkit.ContentType) ([]importkit.LeftOut, error) {
	return []importkit.LeftOut{{Label: "Programme", Why: "blocks"}}, nil
}

// testExport - a source that exports what it was asked for.
func testExport() importkit.Source {
	return importkit.Source{Name: "sheet", Export: &importkit.Exporter{
		New: func(fs *flag.FlagSet) importkit.ExportRunner {
			typ, only, columns := fs.String("type", "", ""), fs.String("only", "", ""), fs.String("columns", "", "")
			return func(_ context.Context, _ importkit.Export, w io.Writer) error {
				_, err := fmt.Fprintf(w, "%s %s %s", *typ, *only, *columns)
				return err
			}
		},
		Page: &importkit.ExportPage{Type: "type", Only: "only", Columns: "columns",
			Read: func(_ context.Context, _ importkit.Export, typ string) (*importkit.ExportColumns, error) {
				if typ != "event" {
					return nil, errors.New("no such type")
				}
				return &importkit.ExportColumns{Columns: []importkit.ExportColumn{{Name: "Title"}}, ExampleOf: "Winter fair"}, nil
			}},
	}}
}

// TestExport - the page's choice becomes the export's flags; what a table
// may have is counted; nothing is read while the source may not run.
func TestExport(t *testing.T) {
	ctx, src := context.Background(), testExport()
	off := errors.New("the module is off")
	var refuse error
	r := testRuns(t, func(c *Config) {
		c.Check = func(context.Context, importkit.Source) error { return refuse }
		c.OpenExport = func(context.Context, importkit.Source) (importkit.Export, error) { return zzExport{}, nil }
	})

	table, err := r.ExportTable(ctx, src, "event")
	if err != nil {
		t.Fatal(err)
	}
	if table.All != 4 || table.Published != 3 || table.Unpublished != 1 || len(table.Columns) != 1 || table.ExampleOf != "Winter fair" || len(table.LeftOut) != 1 {
		t.Errorf("the table may have %+v", table)
	}
	if _, err := r.ExportTable(ctx, src, "page"); err == nil || !strings.Contains(err.Error(), "no such type") {
		t.Errorf("a type that isn't there: %v", err)
	}

	var out bytes.Buffer
	if err := r.Export(ctx, src, ExportChoice{Type: "event", Only: importkit.OnlyPublished, Columns: []string{"path", "title"}}, &out); err != nil || out.String() != "event published path,title" {
		t.Errorf("the export was asked for %q, %v", out.String(), err)
	}
	src.Export.Page.Only = "which"
	if err := r.Export(ctx, src, ExportChoice{Type: "event"}, io.Discard); err == nil || !strings.Contains(err.Error(), "-which") {
		t.Errorf("a flag the export hasn't: %v", err)
	}

	refuse = off
	if _, err := r.ExportTable(ctx, src, "event"); !errors.Is(err, off) {
		t.Errorf("the table of a module that is off: %v", err)
	}
	if err := r.Export(ctx, src, ExportChoice{Type: "event"}, io.Discard); !errors.Is(err, off) {
		t.Errorf("the export of a module that is off: %v", err)
	}
}
