package tableimport

import (
	"bytes"
	"context"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/table"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// zzSite - a site with one type, of books (zzTargets): only what reading a
// table's columns asks of an import.
type zzSite struct {
	importkit.Import
	targets []importkit.Target
}

func (s zzSite) ContentType(_ context.Context, name string) (*importkit.ContentType, error) {
	if name != "book" {
		return nil, nil
	}
	return &importkit.ContentType{Name: name}, nil
}

func (s zzSite) Targets(context.Context, *importkit.ContentType) ([]importkit.Target, error) {
	return s.targets, nil
}

// TestPageOptions - every option of the page is a flag of the command, a
// choice's values are ones the flag takes, the default among them; so are
// the flags of the table itself.
func TestPageOptions(t *testing.T) {
	src := Source("csv_import")
	fs := flag.NewFlagSet("csv", flag.ContinueOnError)
	src.New(fs)
	for _, name := range []string{src.Page.Table.Map, src.Page.Table.Failed} {
		if fs.Lookup(name) == nil {
			t.Errorf("no flag -%s", name)
		}
	}
	for _, o := range src.Page.Options {
		f := fs.Lookup(o.Flag)
		if f == nil {
			t.Errorf("no flag -%s", o.Flag)
			continue
		}
		if o.Kind != importkit.OptionChoice {
			continue
		}
		if !slices.ContainsFunc(o.Choices, func(c importkit.Choice) bool { return c.Value == f.DefValue }) {
			t.Errorf("-%s: its default %q isn't among the choices", o.Flag, f.DefValue)
		}
		for _, c := range o.Choices {
			if err := fs.Set(o.Flag, c.Value); err != nil {
				t.Errorf("-%s %q: %v", o.Flag, c.Value, err)
			}
			switch o.Flag {
			case "delimiter":
				if _, err := table.ParseDelimiter(c.Value); err != nil {
					t.Errorf("the delimiter %q: %v", c.Value, err)
				}
			case "encoding":
				name := filepath.Join(t.TempDir(), "a.csv")
				if err := os.WriteFile(name, []byte("A,B\n1,2\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if tbl, err := table.Open(name, table.Options{Encoding: c.Value}); err == nil {
					_ = tbl.Close()
				} else if c.Value != "utf-16le" {
					t.Errorf("the encoding %q: %v", c.Value, err)
				}
			}
		}
	}
}

// TestReadColumns - the table's columns for the page: a few different
// values of each, where they go by their names or as chosen before; what
// can't be read is told.
func TestReadColumns(t *testing.T) {
	en, _ := zzTargets()
	name := filepath.Join(t.TempDir(), "books.csv")
	if err := os.WriteFile(name, []byte("Title;Cost;Photo;Photo;;Note\nIvy;10;a.png;;x;\nMoss;10;;;;one  two\nFern;12;;;;\nRoses;15;;;;"+strings.Repeat("long ", 100)+"\nLast;16;;;;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readColumns(context.Background(), zzSite{targets: en}, importkit.TableInput{Path: name, Options: map[string]string{"type": "book"}}); err == nil {
		t.Error("two columns of one name are read")
	}
	if err := os.WriteFile(name, []byte("Title;Cost;Photo;Photo 2;;Note\nIvy;10;a.png;;x;\nMoss;10;;;;one  two\nFern;12;;;;\nRoses;15;;;;"+strings.Repeat("long ", 100)+"\nLast;16;;;;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(columns map[string]string) *importkit.TableColumns {
		t.Helper()
		got, err := readColumns(context.Background(), zzSite{targets: en}, importkit.TableInput{Path: name, Options: map[string]string{"type": "book"}, Columns: columns})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	places := func(c *importkit.TableColumns) string {
		var out []string
		for _, col := range c.Columns {
			out = append(out, col.Name+"="+col.Target)
		}
		return strings.Join(out, ",")
	}
	got := read(nil)
	if got.Rows != 5 || places(got) != "Title=title,Cost=,Photo=field_photo,Photo 2=,Note=" {
		t.Errorf("%d rows, %s", got.Rows, places(got))
	}
	if want := []string{"10", "12", "15"}; !slices.Equal(got.Columns[1].Samples, want) {
		t.Errorf("the samples: %q, want %q", got.Columns[1].Samples, want)
	}
	if s := got.Columns[4].Samples; len(s) != 2 || s[0] != "one two" || len(s[1]) > sampleLength+3 {
		t.Errorf("the samples of a text: %q", s)
	}
	if len(got.Columns[3].Samples) != 0 || !strings.Contains(got.Read, "utf-8") || !strings.Contains(got.Read, `";"`) {
		t.Errorf("an empty column: %q; how it was read: %s", got.Columns[3].Samples, got.Read)
	}
	if want := map[string]string{"publish": "The items of this type are published by their editorial workflow.", "no-new-terms": ""}; !maps.Equal(got.Locked, want) {
		t.Errorf("the options that change nothing: %v", got.Locked)
	}
	// As chosen for the last table: a column sent nowhere stays there, a
	// field that is gone is nowhere, a value for one column only.
	if got := places(read(map[string]string{"Title": "", "Cost": "field_price", "Photo 2": "field_photo", "Note": "field_gone", "Other": "path"})); got != "Title=,Cost=field_price,Photo=field_photo,Photo 2=field_photo,Note=" {
		t.Errorf("as chosen: %s", got)
	}
	if got := places(read(map[string]string{"Cost": "title"})); got != "Title=,Cost=title,Photo=field_photo,Photo 2=,Note=" {
		t.Errorf("a place taken: %s", got)
	}

	if got.Defaults != nil {
		t.Errorf("a key without the addresses: %v", got.Defaults)
	}
	if got := read(map[string]string{"Note": "path"}); got.Defaults["key"] != "Note" {
		t.Errorf("the addresses aren't the key: %v", got.Defaults)
	}

	for _, options := range []map[string]string{{"type": "page"}, {"type": "book", "delimiter": "x1"}, {"type": "book", "encoding": "klingon"}} {
		if _, err := readColumns(context.Background(), zzSite{targets: en}, importkit.TableInput{Path: name, Options: options}); !i18n.IsUserError(err) {
			t.Errorf("%v: %v", options, err)
		}
	}
}

// TestSample - a table to fill in: the title and the fields by the names
// that find them, for the spreadsheets of the language.
func TestSample(t *testing.T) {
	en, de := zzTargets()
	en = append(en, importkit.Target{Name: "field_date", Label: "Date", Kind: importkit.KindDate}, importkit.Target{Name: "field_date:time", Label: "Date: time", Kind: importkit.KindTime})
	for _, c := range []struct {
		lang, want string
		targets    []importkit.Target
	}{
		{"en", "\ufeffTitle,Author,field_name,Photo,Price,field_note,field_note_2,Date\n", en},
		{"de", "\ufeffTitel;Author;Title;Photo;Price;field_note;field_note_2\n", de},
	} {
		name, data, err := sample(i18n.WithLang(context.Background(), c.lang), zzSite{targets: c.targets}, map[string]string{"type": "book"})
		if err != nil || name != "book.csv" || string(data) != c.want {
			t.Errorf("%s: %s, %q, %v, want %q", c.lang, name, data, err, c.want)
		}
	}
}

// TestExportPage - the page's flags are the command's; its columns are
// those of the whole table, named as there; the examples are of the fullest
// item, what it has nothing for - of another, told so; the address is always
// there, the usual ones as the command has them.
func TestExportPage(t *testing.T) {
	page := exportPage()
	fs := flag.NewFlagSet("csv", flag.ContinueOnError)
	exporter().New(fs)
	for _, name := range []string{page.Type, page.Only, page.Columns} {
		if fs.Lookup(name) == nil {
			t.Errorf("no flag -%s", name)
		}
	}

	exp := &zzExport{zzSite: zzSite{targets: zzExportTargets()}, items: []map[string][]string{
		{"title": {"First"}, "path": {"a/one"}, "field_price": {"5"}, "field_photo": {"https://example.com/a.png", "https://example.com/b.png"}},
		{"title": {"Second\n  one"}, "path": {"a/two"}, "field_note": {strings.Repeat("long ", 100)}},
	}}
	table, err := exportTable(context.Background(), exp, "book")
	if err != nil {
		t.Fatal(err)
	}
	if table.ExampleOf != "First" {
		t.Errorf("the examples are of %q", table.ExampleOf)
	}
	if exp.asked.Limit != exampleItems || exp.asked.Only != "" {
		t.Errorf("the examples are of %+v", exp.asked)
	}
	var out bytes.Buffer
	if err := Export(context.Background(), exp, ExportOptions{Type: "book", Columns: allColumns}, &out); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(strings.TrimPrefix(out.String(), "\ufeff"), "\n")
	var names []string
	for i, c := range table.Columns {
		if c.Target.Name != exp.asked.Targets[i] {
			t.Errorf("the column %d is %s, in the table %s", i, c.Target.Name, exp.asked.Targets[i])
		}
		if want := c.Target.Name == importkit.TargetPath; c.Always != want {
			t.Errorf("%s: always %v", c.Target.Name, c.Always)
		}
		if want := c.Target.Name != importkit.TargetAuthor; c.Usual != want {
			t.Errorf("%s: usual %v", c.Target.Name, c.Usual)
		}
		names = append(names, c.Name)
		want, ok := map[string]string{"title": "First", "path": "a/one", "field_price": "5", "field_photo": "https://example.com/a.png, https://example.com/b.png", "created": ""}[c.Target.Name]
		if ok && c.Example != want {
			t.Errorf("%s: the example %q, want %q", c.Target.Name, c.Example, want)
		}
		other := ""
		if c.Target.Name == "field_note" {
			other = "Second one"
		}
		if c.ExampleOf != other {
			t.Errorf("%s: the example is of %q, want %q", c.Target.Name, c.ExampleOf, other)
		}
		if c.Target.Name == "field_note" && (len([]rune(c.Example)) > sampleLength+1 || !strings.HasPrefix(c.Example, "long long")) {
			t.Errorf("a long text's example: %q", c.Example)
		}
	}
	if got := strings.Join(names, ","); got != header {
		t.Errorf("the columns are %s, the table has %s", got, header)
	}
	if _, err := exportTable(context.Background(), exp, "page"); err == nil {
		t.Error("the columns of a type that isn't there")
	}
}

// TestGiveExamples - the fullest item's, the newest of such; a gap is
// filled from the newest item that has something there; no items - none.
func TestGiveExamples(t *testing.T) {
	for name, c := range map[string]struct {
		items [][]string
		of    string
		want  string
	}{
		"none":             {nil, "", "||"},
		"the fullest":      {[][]string{{"Moss", "1", "a"}, {"Fern", "2", ""}}, "Moss", "Moss|1|a"},
		"the newest":       {[][]string{{"Moss", "1", ""}, {"Fern", "2", ""}}, "Fern", "Fern|2|"},
		"a gap":            {[][]string{{"Moss", "", "a"}, {"Reed", "", "b"}, {"Fern", "2", ""}}, "Fern", "Fern|2|b (Reed)"},
		"nobody's":         {[][]string{{"Moss", "", ""}}, "Moss", "Moss||"},
		"the fullest, old": {[][]string{{"Moss", "1", "a"}, {"Reed", "", ""}, {"Fern", "", "b"}}, "Moss", "Moss|1|a"},
	} {
		table := &importkit.ExportColumns{}
		for _, target := range []string{importkit.TargetTitle, "field_price", "field_note"} {
			table.Columns = append(table.Columns, importkit.ExportColumn{Target: importkit.Target{Name: target}})
		}
		giveExamples(table, c.items)
		var got []string
		for _, col := range table.Columns {
			cell := col.Example
			if col.ExampleOf != "" {
				cell += " (" + col.ExampleOf + ")"
			}
			got = append(got, cell)
		}
		if table.ExampleOf != c.of || strings.Join(got, "|") != c.want {
			t.Errorf("%s: of %q %q, want of %q %q", name, table.ExampleOf, strings.Join(got, "|"), c.of, c.want)
		}
	}
}
