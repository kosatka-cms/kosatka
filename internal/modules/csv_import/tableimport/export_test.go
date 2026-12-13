package tableimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/table"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// zzExport - an export from zzSite: its items, what it was asked for, what
// it told.
type zzExport struct {
	importkit.Export
	zzSite
	items []map[string][]string
	asked importkit.ItemQuery
	told  bytes.Buffer
}

func (e *zzExport) ContentType(ctx context.Context, name string) (*importkit.ContentType, error) {
	return e.zzSite.ContentType(ctx, name)
}

func (e *zzExport) Targets(ctx context.Context, ct *importkit.ContentType) ([]importkit.Target, error) {
	return e.zzSite.Targets(ctx, ct)
}

func (e *zzExport) Out() io.Writer { return &e.told }

func (e *zzExport) LeftOut(context.Context, *importkit.ContentType) ([]importkit.LeftOut, error) {
	return []importkit.LeftOut{{Label: "Scans", Why: "its files are private"}}, nil
}

func (e *zzExport) Items(_ context.Context, q importkit.ItemQuery, fn func(importkit.ItemValues) error) error {
	e.asked = q
	for i, values := range e.items {
		if err := fn(importkit.ItemValues{ID: i + 1, Values: values}); err != nil {
			return err
		}
	}
	return nil
}

// zzExportTargets - zzTargets as an export has them: all can be written but
// the address at the source.
func zzExportTargets() []importkit.Target {
	targets, _ := zzTargets()
	targets = slices.Clone(targets)
	for i := range targets {
		targets[i].Exports = targets[i].Name != importkit.TargetOldPath
		targets[i].Multiple = targets[i].Name == "field_photo"
	}
	return targets
}

// TestExport - the table's columns are named so that each finds its target
// again, its cells are read as they were; the usual columns, those named
// with the address, all of them.
func TestExport(t *testing.T) {
	items := []map[string][]string{
		{"title": {"=1+1"}, "path": {"a/one"}, "field_price": {"-5.5"}, "field_photo": {"https://example.com/a,b.png", "", "c\\"}, "field_note": {"two\nlines; \"quoted\""}, "author": {"editor"}},
		{"title": {"Two"}, "path": {"a/two"}},
	}
	run := func(opts ExportOptions) (*zzExport, [][]string) {
		t.Helper()
		exp := &zzExport{zzSite: zzSite{targets: zzExportTargets()}, items: items}
		opts.Type = "book"
		var out bytes.Buffer
		if err := Export(context.Background(), exp, opts, &out); err != nil {
			t.Fatalf("%+v: %v", opts, err)
		}
		text, ok := strings.CutPrefix(out.String(), "\ufeff")
		if !ok {
			t.Error("no mark of the encoding")
		}
		rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
		if err != nil {
			t.Fatalf("%v\n%s", err, text)
		}
		return exp, rows
	}

	exp, rows := run(ExportOptions{Columns: allColumns, Only: importkit.OnlyPublished, Limit: 7})
	if exp.asked.Only != importkit.OnlyPublished || exp.asked.Limit != 7 || exp.asked.Type.Name != "book" {
		t.Errorf("asked for %+v", exp.asked)
	}
	if told := exp.told.String(); !strings.Contains(told, "Rows: 2, columns: ") || !strings.Contains(told, `Not in the table: "Scans" (its files are private).`) {
		t.Errorf("told: %s", told)
	}
	// The columns by their names, without a choice: each to its own target.
	m, err := siteMatcher(context.Background(), exp, &importkit.ContentType{Name: "book"}, exp.targets)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range rows[0] {
		if found := m.find(name); found == nil || found.Name != exp.asked.Targets[i] {
			t.Errorf("the column %q of %s goes to %+v", name, exp.asked.Targets[i], found)
		}
	}
	cell := func(target string) string { return rows[1][slices.Index(exp.asked.Targets, target)] }
	for target, want := range map[string]string{"title": "'=1+1", "field_price": "-5.5", "field_photo": `https://example.com/a\,b.png, , c\`, "field_note": "two\nlines; \"quoted\"", "author": "editor"} {
		if got := cell(target); got != want {
			t.Errorf("%s: %q, want %q", target, got, want)
		}
	}
	if slices.Contains(exp.asked.Targets, importkit.TargetOldPath) {
		t.Error("the address at the source is a column")
	}

	usually, _ := run(ExportOptions{})
	if slices.Contains(usually.asked.Targets, importkit.TargetAuthor) || !slices.Contains(usually.asked.Targets, importkit.TargetPath) || !slices.Contains(usually.asked.Targets, "field_price") {
		t.Errorf("the usual columns: %v", usually.asked.Targets)
	}
	some, _ := run(ExportOptions{Columns: " field_price, title,"})
	if want := []string{"title", "path", "field_price"}; !slices.Equal(some.asked.Targets, want) {
		t.Errorf("those named: %v, want %v", some.asked.Targets, want)
	}

	for _, tc := range []struct {
		opts ExportOptions
		want string
	}{
		{ExportOptions{Type: "page"}, `"page"`}, {ExportOptions{Type: "book", Columns: "title,old_path"}, `"old_path"`}, {ExportOptions{Type: "book", Only: "new"}, `"new"`},
	} {
		if err := Export(context.Background(), &zzExport{zzSite: zzSite{targets: zzExportTargets()}}, tc.opts, io.Discard); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %s", tc.opts, err, tc.want)
		}
	}
	full := errors.New("the disk is full")
	if err := Export(context.Background(), &zzExport{zzSite: zzSite{targets: zzExportTargets()}, items: items}, ExportOptions{Type: "book"}, zzFull{full}); !errors.Is(err, full) {
		t.Errorf("a table not written: %v", err)
	}
}

// zzFull - a file nothing can be written to.
type zzFull struct{ err error }

func (w zzFull) Write([]byte) (int, error) { return 0, w.err }

// TestExportFlags - the flags make the options; without a type it is told
// how to ask.
func TestExportFlags(t *testing.T) {
	fs := flag.NewFlagSet("csv", flag.ContinueOnError)
	run := exporter().New(fs)
	if err := run(context.Background(), &zzExport{}, io.Discard); err == nil || !strings.Contains(err.Error(), "-type") {
		t.Errorf("without a type: %v", err)
	}
	fs = flag.NewFlagSet("csv", flag.ContinueOnError)
	run = exporter().New(fs)
	if err := fs.Parse([]string{"-type", "book", "-fields"}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), &zzExport{zzSite: zzSite{targets: zzExportTargets()}}, &out); err != nil || !strings.Contains(out.String(), "field_photo") || strings.Contains(out.String(), "old_path") {
		t.Errorf("the columns there may be: %v\n%s", err, out.String())
	}
}

// TestExportRead - the table is read back by the import's own reader: the
// names and the cells as they were.
func TestExportRead(t *testing.T) {
	exp := &zzExport{zzSite: zzSite{targets: zzExportTargets()}, items: []map[string][]string{{"title": {"'=x"}, "path": {"+1"}}, {"title": {"-5"}, "path": {"@b"}}}}
	var out bytes.Buffer
	if err := Export(context.Background(), exp, ExportOptions{Type: "book", Columns: "title"}, &out); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "books.csv")
	if err := os.WriteFile(name, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	tbl, err := table.Open(name, table.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tbl.Close() }()
	var got []map[string]string
	for {
		row, err := tbl.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || row.Err != nil {
			t.Fatal(err, row.Err)
		}
		cells := map[string]string{}
		for i, column := range tbl.Columns {
			cells[column] = row.Cells[i]
		}
		got = append(got, cells)
	}
	want := []map[string]string{{"Title": "'=x", "Address": "+1"}, {"Title": "-5", "Address": "@b"}}
	if !slices.EqualFunc(got, want, maps.Equal) {
		t.Errorf("read back: %v, want %v", got, want)
	}
}
