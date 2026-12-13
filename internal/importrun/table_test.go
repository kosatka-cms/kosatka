package importrun

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// testTable - a source whose file is a table, an option of each place; got
// is given the flags and the arguments of its runs, in their order.
func testTable(got func(flags string)) importkit.Source {
	return importkit.Source{
		Name: "sheet", Module: "sheet_import",
		New: func(fs *flag.FlagSet) importkit.Runner {
			var maps []string
			typ, encoding := fs.String("type", "article", ""), fs.String("encoding", "", "")
			key, failed := fs.String("key", "", ""), fs.String("failed", "", "")
			publish := fs.Bool("publish", false, "")
			fs.Func("map", "", func(s string) error { maps = append(maps, s); return nil })
			return func(_ context.Context, _ importkit.Import, args []string) error {
				got(fmt.Sprintf("type=%s encoding=%s key=%s publish=%v map=%s", *typ, *encoding, *key, *publish, strings.Join(maps, "|")))
				if *failed == "" || len(args) != 1 {
					return errors.New("no file")
				}
				return os.WriteFile(*failed, []byte("the rows"), 0o600)
			}
		},
		Page: &importkit.Page{
			Title: "Import a sheet", File: &importkit.FileInput{Label: "Table", Extensions: []string{".csv"}},
			Options: []importkit.Option{
				{Flag: "type", Label: "Type", Kind: importkit.OptionContentType, Place: importkit.PlaceFile},
				{Flag: "encoding", Label: "Encoding", Kind: importkit.OptionChoice, Place: importkit.PlaceReading},
				{Flag: "key", Label: "Key", Kind: importkit.OptionColumn},
				{Flag: "publish", Label: "Publish", Kind: importkit.OptionSwitch},
			},
			Table: &importkit.TablePage{
				Map: "map", Failed: "failed",
				Read: func(_ context.Context, _ importkit.Import, in importkit.TableInput) (*importkit.TableColumns, error) {
					data, err := os.ReadFile(in.Path)
					return &importkit.TableColumns{Read: fmt.Sprintf("%s %s %v", data, in.Options["type"], in.Columns)}, err
				},
			},
		},
	}
}

// tellRows - the rows a run of a table tells: of each state, one imported
// without its picture.
func tellRows(job Job, count int) {
	job.OnRows(count)
	for i := range count {
		row := importkit.RowResult{Number: i + 2, ItemResult: importkit.ItemResult{Title: fmt.Sprintf("Row %d", i+2), State: importkit.ItemNew, NewTerms: []string{fmt.Sprintf("Term %d", i)}}}
		switch i {
		case 0:
			row.State, row.NewTerms = importkit.ItemChanged, nil
			row.Changes = []importkit.ItemChange{{Label: "Price", Old: "1", New: "2"}}
		case 1:
			row.State, row.NewTerms = importkit.ItemRefused, nil
			row.Problems = []importkit.ItemProblem{{Label: "Date", Text: "no such date"}}
		case 2:
			row.State, row.NewTerms = importkit.ItemSame, nil
		case 3:
			row.State, row.NewTerms = importkit.ItemGone, nil
		case 4:
			row.Published, row.Files = true, 1
			row.Warnings = []importkit.ItemProblem{{Label: "Picture", Text: "not found"}}
		}
		job.OnRow(row)
	}
}

// TestTableRows - what came of a table's rows: counted, the list of each
// kind read in parts; the rows not imported kept as a table named after
// the uploaded one; the next check's rows take the place of the last
// one's, another file leaves none.
func TestTableRows(t *testing.T) {
	ctx := context.Background()
	src := testTable(func(string) {})
	count := 50
	r := testRuns(t, func(c *Config) {
		c.Run = func(ctx context.Context, job Job) (bool, error) {
			tellRows(job, count)
			job.OnRedirects(2, []string{"/old"})
			return !job.DryRun, job.Run(ctx, nil, job.Args)
		}
	})
	upload := func() {
		t.Helper()
		if err := r.Upload(src, "Events 2027.csv", 2, strings.NewReader("hi")); err != nil {
			t.Fatal(err)
		}
	}
	upload()
	if err := r.Start(ctx, src, StartConfig{DryRun: true, Options: map[string]string{"type": "event"}, Columns: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	st := waitRun(t, r, src)
	if !st.Checked() || st.Rows == nil {
		t.Fatalf("the check: %+v", st)
	}
	got := *st.Rows
	if len(got.Terms) != maxNamed || got.Terms[0] != "Term 4" {
		t.Errorf("the terms named: %v", got.Terms)
	}
	got.Terms, got.NoRedirect = nil, nil
	if want := (Rows{Total: 50, Done: 50, New: 46, Drafts: 45, Changed: 1, Same: 1, Refused: 1, Gone: 1, Warned: 1, Files: 1, TermCount: 46, Redirects: 2, NoRedirectCount: 1}); !equalRows(got, want) {
		t.Errorf("the counts: %+v, want %+v", got, want)
	}

	for _, c := range []struct {
		kind        string
		from, limit int
		want        string
		more        bool
	}{
		{"new", 0, 3, "6 7 8", true}, {"new", 44, 3, "50 51", false}, {"new", 43, 3, "49 50 51", false}, {"new", 100, 3, "", false},
		{"changed", 0, 3, "2", false}, {"refused", 0, 3, "3", false}, {"gone", 0, 3, "5", false}, {"warned", 0, 3, "6", false},
		{"same", 0, 3, "", false}, {"../state", 0, 3, "", false},
	} {
		rows, more, err := r.Rows(src, c.kind, c.from, c.limit)
		var numbers []string
		for _, row := range rows {
			numbers = append(numbers, fmt.Sprint(row.Number))
		}
		if got := strings.Join(numbers, " "); err != nil || got != c.want || more != c.more {
			t.Errorf("Rows(%s, %d, %d) = %q, %v, %v, want %q, %v", c.kind, c.from, c.limit, got, more, err, c.want, c.more)
		}
	}
	if rows, _, _ := r.Rows(src, "changed", 0, 1); len(rows) != 1 || rows[0].Changes[0] != (importkit.ItemChange{Label: "Price", Old: "1", New: "2"}) {
		t.Errorf("a changed row: %+v", rows)
	}
	failed := func() (string, string) {
		t.Helper()
		f, name, err := r.Failed(src)
		if err != nil || f == nil {
			t.Helper()
			return "", fmt.Sprint(err)
		}
		defer func() { _ = f.Close() }()
		data, _ := io.ReadAll(f)
		return name, string(data)
	}
	if name, data := failed(); name != "Events 2027-not-imported.csv" || data != "the rows" {
		t.Errorf("the rows not imported: %q, %q", name, data)
	}

	// The import deletes the table, not what came of its rows.
	if err := r.Start(ctx, src, StartConfig{}); err != nil {
		t.Fatal(err)
	}
	if st := waitRun(t, r, src); st.Stage != StageDone || st.HasFile || st.Rows.Writes() != 47 {
		t.Errorf("the import: %+v", st)
	}
	if name, _ := failed(); name == "" {
		t.Error("the rows not imported aren't kept after the import")
	}

	// No mistakes: no table of them.
	upload()
	if rows, _, _ := r.Rows(src, "new", 0, 1); len(rows) != 0 {
		t.Error("the rows of the earlier file")
	}
	count = 1
	if err := r.Start(ctx, src, StartConfig{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, src)
	if rows, _, _ := r.Rows(src, "new", 0, 1); len(rows) != 0 {
		t.Error("the rows of the earlier check")
	}
	if name, _ := failed(); name != "" {
		t.Errorf("a table of no rows: %s", name)
	}
}

// equalRows - whether a and b count the same, the names aside.
func equalRows(a, b Rows) bool { return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b) }

// TestTableColumns - the columns' step: the options of the file's step
// first; the places chosen go to the run's flags and are kept for the next
// table of the same type, with the settings but not how the file was read,
// also after a reset; another type has its own. A change after the check
// asks for another.
func TestTableColumns(t *testing.T) {
	ctx := context.Background()
	var flags []string
	src := testTable(func(s string) { flags = append(flags, s) })
	r := testRuns(t, func(c *Config) {
		c.Open = func(context.Context, importkit.Source, int) (importkit.Import, error) { return nil, nil }
	})
	state := func() State {
		t.Helper()
		st, err := r.State(src)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := r.ChooseKind(src, map[string]string{"type": "event"}); !errors.Is(err, ErrNoFile) {
		t.Errorf("no file: %v", err)
	}
	if _, err := r.Columns(ctx, src, 1); !errors.Is(err, ErrNoFile) {
		t.Errorf("no file's columns: %v", err)
	}
	must(r.Upload(src, "a.csv", 4, strings.NewReader("text")))
	if state().Columns != nil {
		t.Error("the columns are chosen before they are seen")
	}
	must(r.ChooseKind(src, map[string]string{"type": " event ", "key": "not asked for here"}))
	if st := state(); st.Columns == nil || !maps.Equal(st.Options, map[string]string{"type": "event"}) {
		t.Errorf("the file's step: %+v", st)
	}
	must(r.ChooseColumns(src, map[string]string{"encoding": "windows-1251", "key": "Code", "publish": "true", "nope": "x"}, map[string]string{"Name": "title", "Note=2": ""}))
	if cols, err := r.Columns(ctx, src, 1); err != nil || cols.Read != "text event map[Name:title Note=2:]" {
		t.Errorf("the columns: %+v, %v", cols, err)
	}
	// The same file and type: what was chosen stays.
	must(r.ChooseKind(src, map[string]string{"type": "event"}))
	if st := state(); st.Options["key"] != "Code" || st.Columns["Name"] != "title" {
		t.Errorf("the same type again: %+v", st)
	}
	must(r.Start(ctx, src, StartConfig{DryRun: true}))
	if st := waitRun(t, r, src); !st.Checked() {
		t.Fatalf("the check: %+v", st)
	}
	must(r.ChooseColumns(src, nil, map[string]string{"Name": "title"}))
	if err := r.Start(ctx, src, StartConfig{}); !errors.Is(err, ErrUnready) {
		t.Errorf("the import of what wasn't checked: %v", err)
	}

	must(r.Upload(src, "b.csv", 4, strings.NewReader("next")))
	must(r.ChooseKind(src, map[string]string{"type": "event"}))
	if st := state(); st.Options["key"] != "Code" || st.Options["publish"] != "true" || st.Options["encoding"] != "" || !maps.Equal(st.Columns, map[string]string{"Name": "title", "Note=2": ""}) {
		t.Errorf("the next table of the type: %+v", st)
	}
	must(r.ChooseKind(src, map[string]string{"type": "page"}))
	if st := state(); st.Options["key"] != "" || len(st.Columns) != 0 {
		t.Errorf("a table of another type: %+v", st)
	}
	must(r.Reset(src))
	if files, _ := os.ReadDir(filepath.Join(r.cfg.Dir, "sheet")); len(files) != 1 || files[0].Name() != choicesName {
		t.Errorf("after a reset: %v", files)
	}
	must(r.Upload(src, "c.csv", 4, strings.NewReader("last")))
	must(r.ChooseKind(src, map[string]string{"type": "event"}))
	must(r.Start(ctx, src, StartConfig{DryRun: true}))
	waitRun(t, r, src)
	if want := []string{"type=event encoding=windows-1251 key=Code publish=true map=Name=title|Note=2=", "type=event encoding= key=Code publish=true map=Name=title|Note=2="}; !slices.Equal(flags, want) {
		t.Errorf("the flags: %q, want %q", flags, want)
	}
}

// TestPurgeTable - a table left is deleted with what its check told, the
// choices made for it stay.
func TestPurgeTable(t *testing.T) {
	src := testTable(func(string) {})
	now := time.Now()
	r := testRuns(t, func(c *Config) {
		c.Now = func() time.Time { return now }
		c.Run = func(ctx context.Context, job Job) (bool, error) {
			tellRows(job, 5)
			return false, job.Run(ctx, nil, job.Args)
		}
	})
	if err := r.Upload(src, "a.csv", 2, strings.NewReader("hi")); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background(), src, StartConfig{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, src)
	now = now.Add(KeepUploads + time.Hour)
	if err := r.purge(); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(filepath.Join(r.cfg.Dir, "sheet")); len(files) != 1 || files[0].Name() != choicesName {
		t.Errorf("left after a purge: %v", files)
	}
}

// TestFormColumns - the names and the targets go by their order.
func TestFormColumns(t *testing.T) {
	got := FormColumns([]string{"Name", "", "Note", "Extra"}, []string{"title", "path", ""})
	if !maps.Equal(got, map[string]string{"Name": "title", "Note": ""}) {
		t.Errorf("%v", got)
	}
}
