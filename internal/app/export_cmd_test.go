package app

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// TestParseExport - the source's flags and one file, "-" the output; the
// usage and a wrong line tell what to write.
func TestParseExport(t *testing.T) {
	typ := ""
	src := importkit.Source{Name: "sheet", Export: &importkit.Exporter{
		Summary: "the items as a sheet",
		New: func(fs *flag.FlagSet) importkit.ExportRunner {
			fs.StringVar(&typ, "type", "", "the content type")
			return func(context.Context, importkit.Export, io.Writer) error { return nil }
		},
	}}
	for _, tc := range []struct {
		args string
		file string
		code int
		told string
	}{
		{args: "-type event a.csv", file: "a.csv"}, {args: "-type event"}, {args: "-type event -"},
		{args: "a.csv -type event", code: 2, told: "the flags go before it"}, {args: "-nope", code: 2, told: "-nope"}, {args: "-h", told: "the items as a sheet"},
	} {
		typ = ""
		var out strings.Builder
		r, code := parseExport(src, strings.Fields(tc.args), &out)
		if code != tc.code || !strings.Contains(out.String(), tc.told) || (r == nil) != (tc.told != "") {
			t.Errorf("%q: %+v, exit %d\n%s", tc.args, r, code, out.String())
		}
		if r != nil && (r.file != tc.file || typ != "event") {
			t.Errorf("%q: the file %q, the type %q", tc.args, r.file, typ)
		}
	}
}

// TestWriteWhole - a file is written whole or stays as it was, with
// nothing left beside it.
func TestWriteWhole(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.csv")
	write := func(text string, err error) func(io.Writer) error {
		return func(w io.Writer) error {
			return errors.Join(err, func() error { _, err := io.WriteString(w, text); return err }())
		}
	}
	failed := errors.New("failed")
	for _, tc := range []struct {
		write func(io.Writer) error
		err   error
		want  string
	}{{write("one", nil), nil, "one"}, {write("half", failed), failed, "one"}, {write("two", nil), nil, "two"}} {
		if err := writeWhole(name, tc.write); !errors.Is(err, tc.err) {
			t.Errorf("%v, want %v", err, tc.err)
		}
		if data, err := os.ReadFile(name); err != nil || string(data) != tc.want {
			t.Errorf("the file: %q, %v, want %q", data, err, tc.want)
		}
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("left beside it: %v", files)
	}
	if err := writeWhole(filepath.Join(dir, "none", "a.csv"), write("", nil)); err == nil {
		t.Error("a directory that isn't there")
	}
}
