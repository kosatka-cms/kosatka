// Package table reads a table saved as CSV - by Excel, Google Sheets, an
// accounting system - a row at a time: its encoding and the sign between
// its cells are told by the file itself.
package table

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/language"
	"golang.org/x/text/transform"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Options - how a file is read; what is empty is found out.
type Options struct {
	// Encoding - its name ("utf-8", "windows-1251").
	Encoding string
	// Delimiter - the sign between the cells; 0 - by the first line.
	Delimiter rune
	// Language - the language the table is likely in: which encoding a file
	// that isn't UTF-8 has.
	Language string
}

// Table - a table being read.
type Table struct {
	// Columns - the first row: the columns' names, the empty ones at the
	// end dropped.
	Columns []string
	// Encoding, Delimiter - how it is read.
	Encoding  string
	Delimiter rune

	file io.Closer
	csv  *csv.Reader
	// row - the number of the last row read; last - the line it ended at.
	row, last int
}

// Row - a row of a table.
type Row struct {
	// Number - its number as a spreadsheet shows it: the first row (the
	// columns' names) is 1.
	Number int
	// Cells - one for each column.
	Cells []string
	// Err - the row can't be read as the table's: its quotes, cells past
	// the last column. Cells has what could be.
	Err error
}

// delimiters - the signs a file may have between its cells, the first of
// those met as often wins.
var delimiters = []rune{',', ';', '\t', '|'}

// Open opens the table in the file name and reads its columns' names.
func Open(name string, o Options) (*Table, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	t, err := read(f, o)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	t.file = f
	return t, nil
}

// Close closes the file.
func (t *Table) Close() error {
	if t.file == nil {
		return nil
	}
	return t.file.Close()
}

// read starts the table r holds.
func read(r io.ReadSeeker, o Options) (*Table, error) {
	name, enc, err := findEncoding(r, o)
	if err != nil {
		return nil, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	// A mark of the encoding at the start isn't text.
	text := bufio.NewReaderSize(transform.NewReader(r, unicode.BOMOverride(enc.NewDecoder())), 64<<10)
	t := &Table{Encoding: name, Delimiter: o.Delimiter}
	head, err := text.Peek(32 << 10)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	head = bytes.Clone(head)
	// Excel's own line, not a row: "sep=;".
	if line, _, _ := bytes.Cut(head, []byte("\n")); len(line) < 10 && bytes.HasPrefix(bytes.ToLower(line), []byte("sep=")) {
		if sep, _ := utf8.DecodeRune(bytes.TrimRight(line[4:], "\r")); sep != utf8.RuneError && t.Delimiter == 0 {
			t.Delimiter = sep
		}
		if _, err := text.ReadString('\n'); err != nil {
			return nil, errEmpty()
		}
		head = head[min(len(line)+1, len(head)):]
	}
	if t.Delimiter == 0 {
		t.Delimiter = findDelimiter(string(head))
	}
	t.csv = csv.NewReader(text)
	t.csv.Comma, t.csv.FieldsPerRecord = t.Delimiter, -1
	first, err := t.next()
	switch {
	case errors.Is(err, io.EOF):
		return nil, errEmpty()
	case err != nil:
		return nil, err
	case first.Err != nil:
		return nil, i18n.Errorf("The first row, the columns' names, can't be read: @error", "@error", first.Err)
	}
	return t, t.setColumns(first.Cells)
}

// setColumns takes the columns' names: each its own.
func (t *Table) setColumns(names []string) error {
	seen := map[string]bool{}
	for i, name := range names {
		names[i] = strings.Join(strings.Fields(unguard(name)), " ")
		if key := strings.ToLower(names[i]); key != "" {
			if seen[key] {
				return i18n.Errorf("Two columns are named \"@name\": each needs a name of its own.", "@name", names[i])
			}
			seen[key] = true
		}
	}
	for len(names) > 0 && names[len(names)-1] == "" {
		names = names[:len(names)-1]
	}
	if len(names) == 0 {
		return i18n.Errorf("The first row is empty: it names the columns.")
	}
	t.Columns = names
	return nil
}

// Count - how many rows with anything in them the table in the file name
// has, its columns' names aside.
func Count(name string, o Options) (int, error) {
	t, err := Open(name, o)
	if err != nil {
		return 0, err
	}
	defer func() { _ = t.Close() }()
	for n := 0; ; n++ {
		if _, err := t.Next(); errors.Is(err, io.EOF) {
			return n, nil
		} else if err != nil {
			return 0, err
		}
	}
}

// Next - the next row with anything in it; io.EOF - no more.
func (t *Table) Next() (Row, error) {
	for {
		row, err := t.next()
		if err != nil {
			return Row{}, err
		}
		n := len(row.Cells)
		for n > len(t.Columns) && strings.TrimSpace(row.Cells[n-1]) == "" {
			n--
		}
		if n > len(t.Columns) && row.Err == nil {
			row.Err = i18n.Errorf("the row has more cells (@cells) than the table has columns (@columns): is a cell with \"@delimiter\" in it in quotes?",
				"@cells", n, "@columns", len(t.Columns), "@delimiter", DelimiterName(t.Delimiter))
		}
		cells := make([]string, len(t.Columns))
		empty := true
		for i := range cells {
			if i < len(row.Cells) {
				cells[i] = unguard(row.Cells[i])
				empty = empty && strings.TrimSpace(cells[i]) == ""
			}
		}
		if empty && row.Err == nil {
			continue
		}
		row.Cells = cells
		return row, nil
	}
}

// next - the next row as it is in the file.
func (t *Table) next() (Row, error) {
	cells, err := t.csv.Read()
	if errors.Is(err, io.EOF) {
		return Row{}, io.EOF
	}
	start, end := 0, 0
	var row Row
	if wrong := (*csv.ParseError)(nil); errors.As(err, &wrong) {
		start, end = wrong.StartLine, wrong.Line
		row.Err = quoteError(wrong, t.Delimiter)
	} else if err != nil {
		return Row{}, err
	} else {
		start, _ = t.csv.FieldPos(0)
		end = start
		for _, cell := range cells {
			end += strings.Count(cell, "\n")
		}
	}
	// An empty line is a row of a spreadsheet too.
	t.row += max(start-t.last, 1)
	t.last = max(end, start)
	row.Number, row.Cells = t.row, cells
	return row, nil
}

// quoteError - what's wrong with the quotes of a row.
func quoteError(err *csv.ParseError, delimiter rune) error {
	if errors.Is(err.Err, csv.ErrQuote) {
		return i18n.Errorf("a quote in it isn't closed, or text follows the closed one: a cell with \"@delimiter\", a quote or a line break is put in quotes, a quote in it doubled (\"\")", "@delimiter", DelimiterName(delimiter))
	}
	return i18n.Errorf("a quote inside a cell that isn't in quotes: put the cell in quotes and double the quote in it (\"\")")
}

// unguard - a cell without the apostrophe that keeps a spreadsheet from
// running it as a formula (Guard).
func unguard(cell string) string {
	if rest, ok := strings.CutPrefix(cell, "'"); ok && guardable(rest) {
		return rest
	}
	return cell
}

// Guard - a cell to write: one a spreadsheet would run as a formula gets a
// leading apostrophe, shown as text there. A number below zero isn't one.
func Guard(cell string) string {
	if guardable(cell) && !negative.MatchString(cell) {
		return "'" + cell
	}
	return cell
}

// negative - a number below zero.
var negative = regexp.MustCompile(`^-[0-9]+(?:[.,][0-9]+)?$`)

// guardable - whether Guard and unguard see to the cell: a formula, or
// what would be read as a guarded one - a formula after apostrophes of its
// own.
func guardable(cell string) bool { return formula(strings.TrimLeft(cell, "'")) }

// formula - whether a spreadsheet would run the cell.
func formula(cell string) bool {
	return cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0]))
}

// findEncoding - the encoding of the file r: the one asked for; by its
// mark; UTF-8 when it reads as such; else the one files in the language
// have had.
func findEncoding(r io.Reader, o Options) (string, encoding.Encoding, error) {
	if o.Encoding != "" {
		enc, err := htmlindex.Get(o.Encoding)
		if err != nil {
			return "", nil, i18n.Errorf("There is no encoding \"@name\".", "@name", o.Encoding)
		}
		name, err := htmlindex.Name(enc)
		return name, enc, err
	}
	in := bufio.NewReaderSize(r, 64<<10)
	head, err := in.Peek(4)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", nil, err
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte{0xD0, 0xCF, 0x11, 0xE0}):
		return "", nil, i18n.Errorf("This is a workbook (.xlsx, .xls), not CSV: save the sheet as CSV first.")
	case bytes.HasPrefix(head, []byte{0xFF, 0xFE}):
		return "utf-16le", unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), nil
	case bytes.HasPrefix(head, []byte{0xFE, 0xFF}):
		return "utf-16be", unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), nil
	}
	valid, err := isUTF8(in)
	if err != nil {
		return "", nil, err
	}
	if valid {
		return "utf-8", unicode.UTF8, nil
	}
	tag, err := language.Parse(o.Language)
	if err != nil {
		tag = language.English
	}
	name := htmlindex.LanguageDefault(tag)
	enc, err := htmlindex.Get(name)
	if err != nil {
		return "", nil, fmt.Errorf("the encoding %q: %w", name, err)
	}
	return name, enc, nil
}

// isUTF8 - whether all of r is UTF-8; an error for what isn't a text.
func isUTF8(r io.Reader) (bool, error) {
	buf := make([]byte, 64<<10)
	valid, kept := true, 0
	for {
		n, err := r.Read(buf[kept:])
		data := buf[:kept+n]
		if bytes.IndexByte(data, 0) >= 0 {
			return false, i18n.Errorf("The file isn't a text: save the table as CSV.")
		}
		kept = 0
		for valid && len(data) > 0 {
			c, size := utf8.DecodeRune(data)
			if c == utf8.RuneError && size <= 1 {
				if err == nil && !utf8.FullRune(data) {
					// Cut by the buffer's end.
					kept = copy(buf, data)
					break
				}
				valid = false
			}
			data = data[size:]
		}
		if errors.Is(err, io.EOF) {
			return valid, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// findDelimiter - the sign between the cells of the first line of text: the
// one met most often, not counting those in quotes.
func findDelimiter(text string) rune {
	counts := map[rune]int{}
	quoted := false
line:
	for _, c := range text {
		switch {
		case c == '"':
			quoted = !quoted
		case quoted, c == '\r':
		case c == '\n' && len(counts) > 0:
			break line
		default:
			counts[c]++
		}
	}
	best := delimiters[0]
	for _, d := range delimiters {
		if counts[d] > counts[best] {
			best = d
		}
	}
	return best
}

// DelimiterName - the delimiter d as a person is told it.
func DelimiterName(d rune) string {
	if d == '\t' {
		return "tab"
	}
	return string(d)
}

// ParseDelimiter - the delimiter a person wrote: a sign, "tab" or "\t".
func ParseDelimiter(s string) (rune, error) {
	switch strings.ToLower(s) {
	case "":
		return 0, nil
	case "tab", `\t`:
		return '\t', nil
	}
	c, size := utf8.DecodeRuneInString(s)
	if size != len(s) || c == '"' || c == '\r' || c == '\n' || c == utf8.RuneError {
		return 0, i18n.Errorf("The cells can't be separated by \"@delimiter\": one sign, or \"tab\".", "@delimiter", s)
	}
	return c, nil
}

func errEmpty() error { return i18n.Errorf("The file is empty.") }
