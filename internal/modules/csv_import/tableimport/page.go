package tableimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/table"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/textcut"
)

// The table as its page in the admin shows it: how many of a column's
// values, from how many of the first rows, how long.
const (
	samples      = 3
	sampleRows   = 100
	sampleLength = 120
)

// page - the source's page in the admin: the options of "app import csv"
// but those only a command needs (-name, -failed, -fields).
func page() *importkit.Page {
	return &importkit.Page{
		Title:       i18n.N("Import from CSV"),
		Description: i18n.N("The site's content from a table: Excel, Google Sheets, an accounting system, another CMS."),
		File: &importkit.FileInput{
			Label:      i18n.N("Table"),
			Help:       i18n.N("A CSV file: \"Save as\" in Excel, \"File → Download\" in Google Sheets. The first row names the columns."),
			Extensions: []string{".csv", ".tsv", ".txt"},
		},
		Options: []importkit.Option{
			{Flag: "type", Kind: importkit.OptionContentType, Place: importkit.PlaceFile, Label: i18n.N("What the rows become"), Help: i18n.N("Each row of the table is an item of this type.")},
			{Flag: "encoding", Kind: importkit.OptionChoice, Place: importkit.PlaceReading, Label: i18n.N("Encoding"), Choices: []importkit.Choice{
				{Value: "", Label: i18n.N("Found out")}, {Value: "utf-8", Label: "UTF-8"}, {Value: "windows-1251", Label: "Windows-1251"}, {Value: "windows-1252", Label: "Windows-1252"},
				{Value: "windows-1250", Label: "Windows-1250"}, {Value: "utf-16le", Label: "UTF-16"}}},
			{Flag: "delimiter", Kind: importkit.OptionChoice, Place: importkit.PlaceReading, Label: i18n.N("Between the cells"), Choices: []importkit.Choice{
				{Value: "", Label: i18n.N("Found out")}, {Value: ";", Label: i18n.N("Semicolon")}, {Value: ",", Label: i18n.N("Comma")}, {Value: "tab", Label: i18n.N("Tab")}, {Value: "|", Label: i18n.N("Vertical bar")}}},
			{Flag: "month-first", Kind: importkit.OptionChoice, Place: importkit.PlaceReading, Label: i18n.N("A date like 01/02/2027"), Choices: []importkit.Choice{
				{Value: "false", Label: i18n.N("The day first")}, {Value: "true", Label: i18n.N("The month first")}}},
			{Flag: "key", Kind: importkit.OptionColumn, Label: i18n.N("Know a row by the column"), Help: i18n.N("The next table's row with the same code updates its item instead of adding another one."),
				None: i18n.N("Don't: add every row"), NoneNote: i18n.N("The same table again adds nothing, but a row changed in it comes as a new item.")},
			{Flag: "publish", Kind: importkit.OptionChoice, Label: i18n.N("New items"), Help: i18n.N("They can be published together later, in the list of content."), Choices: []importkit.Choice{
				{Value: "false", Label: i18n.N("Don't publish")}, {Value: "true", Label: i18n.N("Publish at once")}}},
			{Flag: "no-new-terms", Kind: importkit.OptionChoice, Label: i18n.N("Terms the site doesn't have"), Help: i18n.N("A category or a tag named in the table."), Choices: []importkit.Choice{
				{Value: "false", Label: i18n.N("Add them")}, {Value: "true", Label: i18n.N("Skip the row")}}},
			{Flag: "separator", Kind: importkit.OptionChoice, Label: i18n.N("Between several values in a cell"), Help: i18n.N("\"Music, For children\" is two terms."), Choices: []importkit.Choice{
				{Value: ",", Label: i18n.N("Comma")}, {Value: ";", Label: i18n.N("Semicolon")}, {Value: "|", Label: i18n.N("Vertical bar")}, {Value: "", Label: i18n.N("Nothing: a cell is one value")}}},
			{Flag: "clear-empty", Kind: importkit.OptionSwitch, Label: i18n.N("An empty cell empties the field"), Help: i18n.N("Otherwise the item keeps what it has on the site.")},
			{Flag: "recreate", Kind: importkit.OptionSwitch, Label: i18n.N("Bring back what was deleted"), Help: i18n.N("Items of an earlier table deleted on the site since. Otherwise they stay deleted.")},
		},
		Table: &importkit.TablePage{Read: readColumns, Map: "map", Failed: "failed", Sample: sample},
	}
}

// readColumns reads the table in: its columns, where they go as chosen
// before or by their names.
func readColumns(ctx context.Context, imp importkit.Import, in importkit.TableInput) (*importkit.TableColumns, error) {
	ct, targets, err := contentType(ctx, imp, in.Options["type"])
	if err != nil {
		return nil, err
	}
	delimiter, err := table.ParseDelimiter(in.Options["delimiter"])
	if err != nil {
		return nil, err
	}
	t, err := table.Open(in.Path, table.Options{Encoding: in.Options["encoding"], Delimiter: delimiter, Language: i18n.Default()})
	if err != nil {
		return nil, err
	}
	defer func() { _ = t.Close() }()
	m, err := siteMatcher(ctx, imp, ct, targets)
	if err != nil {
		return nil, err
	}
	out := &importkit.TableColumns{
		Read:    i18n.T(ctx, "Read as @encoding, the cells separated by \"@delimiter\"", "@encoding", t.Encoding, "@delimiter", table.DelimiterName(t.Delimiter)),
		Targets: targets, Locked: lockedOptions(ctx, targets),
	}
	cells := make([][]string, len(t.Columns))
	for ; ; out.Rows++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if out.Rows >= sampleRows || row.Err != nil {
			continue
		}
		for i, cell := range row.Cells {
			cell = textcut.Runes(strings.Join(strings.Fields(cell), " "), sampleLength)
			if cell != "" && len(cells[i]) < samples && !slices.Contains(cells[i], cell) {
				cells[i] = append(cells[i], cell)
			}
		}
	}
	places := suggestColumns(t.Columns, in.Columns, m, titleWords(ctx))
	for i, name := range t.Columns {
		if name != "" {
			out.Columns = append(out.Columns, importkit.TableColumn{Name: name, Samples: cells[i], Target: places[i]})
			if places[i] == importkit.TargetPath {
				out.Defaults = map[string]string{"key": name}
			}
		}
	}
	return out, nil
}

// lockedOptions - the options that would change nothing for items with the
// targets.
func lockedOptions(ctx context.Context, targets []importkit.Target) map[string]string {
	locked := map[string]string{}
	has := func(is func(importkit.Target) bool) bool { return slices.ContainsFunc(targets, is) }
	if !has(func(t importkit.Target) bool { return t.Name == importkit.TargetPublished }) {
		locked["publish"] = i18n.T(ctx, "The items of this type are published by their editorial workflow.")
	}
	if !has(func(t importkit.Target) bool { return t.Kind == importkit.KindTerm }) {
		locked["no-new-terms"] = ""
	}
	if !has(func(t importkit.Target) bool { return t.Multiple && t.Name != importkit.TargetOldPath }) {
		locked["separator"] = ""
	}
	return locked
}

// sample - a table of the type's items to fill in: the columns' names, as a
// spreadsheet in the context's language opens it.
func sample(ctx context.Context, imp importkit.Import, options map[string]string) (string, []byte, error) {
	ct, targets, err := contentType(ctx, imp, options["type"])
	if err != nil {
		return "", nil, err
	}
	m, err := siteMatcher(ctx, imp, ct, targets)
	if err != nil {
		return "", nil, err
	}
	var names []string
	for _, t := range targets {
		// A date's time goes with it, in the same cell.
		if t.Kind == importkit.KindTime || (itemPart(t.Name) && t.Name != importkit.TargetTitle) {
			continue
		}
		name := t.Label
		if found := m.find(name); found == nil || found.Name != t.Name {
			name = t.Name
		}
		names = append(names, table.Guard(name))
	}
	var out bytes.Buffer
	// The mark tells a spreadsheet it is UTF-8.
	out.WriteString("\ufeff")
	w := csv.NewWriter(&out)
	w.Comma = spreadsheetDelimiter(i18n.FromContext(ctx))
	if err := w.Write(names); err != nil {
		return "", nil, fmt.Errorf("the sample: %w", err)
	}
	w.Flush()
	return ct.Name + ".csv", out.Bytes(), w.Error()
}

// spreadsheetDelimiter - the sign a spreadsheet of people writing in lang
// expects between the cells: ";" where the comma is the decimal one.
func spreadsheetDelimiter(lang string) rune {
	tag, err := language.Parse(lang)
	if err == nil && strings.Contains(message.NewPrinter(tag).Sprint(number.Decimal(0.5)), ",") {
		return ';'
	}
	return ','
}
