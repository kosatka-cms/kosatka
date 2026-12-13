package table

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// zzOpen opens the table of text in the encoding enc (nil - as it is).
func zzOpen(t *testing.T, text string, enc encoding.Encoding, o Options) (*Table, error) {
	t.Helper()
	if enc != nil {
		var err error
		if text, err = enc.NewEncoder().String(text); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Join(t.TempDir(), "table.csv")
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	tbl, err := Open(name, o)
	if err == nil {
		t.Cleanup(func() { _ = tbl.Close() })
	}
	return tbl, err
}

// zzRows - the rest of the table, each row as "number: a|b" ("!" - not
// readable).
func zzRows(t *testing.T, tbl *Table) []string {
	t.Helper()
	var out []string
	for {
		row, err := tbl.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		s := strconv.Itoa(row.Number) + ": " + strings.Join(row.Cells, "|")
		if row.Err != nil {
			s = strconv.Itoa(row.Number) + "!"
		}
		out = append(out, s)
	}
}

// TestOpen - the encoding and the delimiter told by the file, or asked for.
func TestOpen(t *testing.T) {
	const text = "Код;Название, город;Цена\n1;Ёлка;5\n"
	want := []string{"Код", "Название, город", "Цена"}
	for _, tc := range []struct {
		name      string
		text      string
		enc       encoding.Encoding
		o         Options
		encoding  string
		delimiter rune
	}{
		{"utf-8", text, nil, Options{Language: "ru"}, "utf-8", ';'},
		{"a mark", "\ufeff" + text, nil, Options{}, "utf-8", ';'},
		{"the language's", text, charmap.Windows1251, Options{Language: "ru"}, "windows-1251", ';'},
		{"asked for", text, charmap.KOI8R, Options{Encoding: "koi8-r", Language: "ru"}, "koi8-r", ';'},
		{"utf-16", text, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), Options{}, "utf-16le", ';'},
		{"tabs", strings.ReplaceAll(text, ";", "\t"), nil, Options{}, "utf-8", '\t'},
		{"excel's line", "sep=;\r\n" + text, nil, Options{}, "utf-8", ';'},
		{"quotes", "\"Код\",\"Название, город\",\"Цена\"\n1,Ёлка,5\n", nil, Options{}, "utf-8", ','},
		{"a delimiter asked for", "Код,x;Название, город;Цена", nil, Options{Delimiter: ';'}, "utf-8", ';'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tbl, err := zzOpen(t, tc.text, tc.enc, tc.o)
			if err != nil {
				t.Fatal(err)
			}
			if tbl.Encoding != tc.encoding || tbl.Delimiter != tc.delimiter {
				t.Errorf("%s, %q; want %s, %q", tbl.Encoding, tbl.Delimiter, tc.encoding, tc.delimiter)
			}
			if tc.name == "a delimiter asked for" {
				return
			}
			if !slices.Equal(tbl.Columns, want) {
				t.Errorf("the columns %q", tbl.Columns)
			}
			if rows := zzRows(t, tbl); !slices.Equal(rows, []string{"2: 1|Ёлка|5"}) {
				t.Errorf("the rows %q", rows)
			}
		})
	}
	// A letter cut by the reading's blocks is a letter.
	long := "a;b\n" + strings.Repeat("ж", 70000) + ";x" + strings.Repeat("ж", 70000) + "\n"
	if tbl, err := zzOpen(t, long, nil, Options{Language: "ru"}); err != nil || tbl.Encoding != "utf-8" {
		t.Errorf("a long file: %v", err)
	}
}

// TestOpenRefused - what isn't a table says why.
func TestOpenRefused(t *testing.T) {
	for text, want := range map[string]string{
		"":                        "empty",
		"\n\n":                    "empty",
		";;\n1;2;3\n":             "first row is empty",
		"Name;Price;name\n":       "named \"name\"",
		"PK\x03\x04...":           "workbook",
		"\xD0\xCF\x11\xE0...":     "workbook",
		"a;b\x00\x01":             "isn't a text",
		"\"Name;Price\n1;2\n":     "first row",
		"sep=;":                   "empty",
		"Na\"me;Price\n1;2\n":     "first row",
		"sep=;\n\n":               "empty",
		"\ufeff":                  "empty",
		"\xFF\xFEa\x00;\x00;\x00": "",
	} {
		_, err := zzOpen(t, text, nil, Options{})
		if want == "" && err == nil {
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	if _, err := zzOpen(t, "a;b", nil, Options{Encoding: "klingon"}); err == nil || !strings.Contains(err.Error(), "klingon") {
		t.Errorf("an unknown encoding: %v", err)
	}
}

// TestRows - the rows by a spreadsheet's numbers: an empty line counts and
// isn't told, a cell of several lines is one row, a row short of cells is
// filled, one with more or with broken quotes is told and the next ones
// are read.
func TestRows(t *testing.T) {
	tbl, err := zzOpen(t, strings.Join([]string{
		"A;B;;", "1;2", "", `3;"two`, `lines";;;`, ";;", " ; ", "4;5;6", `5;a"b`, "6", "'=SUM(A1);'a", `7;"x" y`, "8;9",
	}, "\r\n"), nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2: 1|2", "4: 3|two\nlines", "7!", "8!", "9: 6|", "10: =SUM(A1)|'a", "11!", "12: 8|9"}
	if got := zzRows(t, tbl); !slices.Equal(got, want) {
		t.Errorf("%q\nwant\n%q", got, want)
	}
}

// TestParseDelimiter - a sign or a tab; Guard and unguard are each other's.
func TestParseDelimiter(t *testing.T) {
	for in, want := range map[string]rune{"": 0, ";": ';', "tab": '\t', `\t`: '\t', "|": '|'} {
		if got, err := ParseDelimiter(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{";;", "\"", "\n"} {
		if _, err := ParseDelimiter(in); err == nil {
			t.Errorf("%q as a delimiter", in)
		}
	}
	for cell, want := range map[string]string{"=1+1": "'=1+1", "+371 2": "'+371 2", "-5": "-5", "-5,25": "-5,25", "-5+1": "'-5+1", "@x": "'@x", "x": "x", "'x": "'x", "'=1": "''=1", "'-5": "''-5", "": ""} {
		got := Guard(cell)
		if got != want {
			t.Errorf("%q is written as %q, want %q", cell, got, want)
		}
		if back := unguard(got); back != cell {
			t.Errorf("%q came back as %q", cell, back)
		}
	}
}
