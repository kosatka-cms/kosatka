package tableimport

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/table"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// progressEvery - after how many rows the import tells how far it is.
const progressEvery = 500

// importer - one import's state.
type importer struct {
	imp     importkit.Import
	opts    Options
	ct      *importkit.ContentType
	columns []column
	// key - the column of the keys; -1 - none.
	key int
	rep *Report
	// keys - the keys met, each with its row; lines - how many rows of the
	// same cells were.
	keys   map[string]int
	lines  map[string]int
	failed *failedRows
}

// Run imports the table opts.File through imp; the report (written to
// imp.Out() too) tells what came of its rows. A row with a mistake is
// skipped and told, the rest are imported. An error stops the import: what
// was imported stays, and a second run goes on.
func Run(ctx context.Context, imp importkit.Import, opts Options) (*Report, error) {
	ct, targets, err := contentType(ctx, imp, opts.Type)
	if err != nil {
		return nil, err
	}
	delimiter, err := table.ParseDelimiter(opts.Delimiter)
	if err != nil {
		return nil, err
	}
	imp.Progress(i18n.T(ctx, "reading the table"))
	t, err := table.Open(opts.File, table.Options{Encoding: opts.Encoding, Delimiter: delimiter, Language: i18n.Default()})
	if err != nil {
		return nil, fmt.Errorf("the table: %w", err)
	}
	defer func() { _ = t.Close() }()

	im := &importer{imp: imp, opts: opts, ct: ct, keys: map[string]int{}, lines: map[string]int{}}
	m, err := siteMatcher(ctx, imp, ct, targets)
	if err != nil {
		return nil, err
	}
	if im.columns, err = matchColumns(t.Columns, opts.Map, m); err != nil {
		return nil, err
	}
	if im.key, err = keyColumn(t.Columns, opts.Key, im.columns); err != nil {
		return nil, err
	}
	if im.key < 0 && !im.has(importkit.TargetTitle) {
		return nil, i18n.Errorf("No column goes to the title: a new item needs one.")
	}
	origin := ct.Name
	if name := strings.TrimSpace(opts.Name); name != "" {
		origin += " " + name
	}
	if err := imp.Origin(ctx, origin); err != nil {
		return nil, err
	}
	rows, err := table.Count(opts.File, table.Options{Encoding: t.Encoding, Delimiter: t.Delimiter})
	if err != nil {
		return nil, fmt.Errorf("the table: %w", err)
	}
	imp.Rows(rows)
	im.rep = &Report{
		DryRun: imp.DryRun(), File: opts.File, Encoding: t.Encoding, Delimiter: table.DelimiterName(t.Delimiter),
		columns: im.columns, key: im.key,
	}
	if opts.Failed != "" {
		if im.failed, err = newFailedRows(ctx, opts.Failed, opts.File, t); err != nil {
			return nil, err
		}
	}
	err = im.rows(ctx, t)
	im.rep.Write(ctx, imp.Out())
	if im.failed != nil {
		err = errors.Join(err, im.failed.close())
	}
	return im.rep, err
}

// has - whether a column goes to the target.
func (im *importer) has(target string) bool {
	for _, c := range im.columns {
		if c.target != nil && c.target.Name == target {
			return true
		}
	}
	return false
}

// rows imports the table's rows, each on its own.
func (im *importer) rows(ctx context.Context, t *table.Table) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the table: %w", err)
		}
		im.rep.Rows++
		res, err := im.row(ctx, row)
		if err != nil {
			return fmt.Errorf("row %d: %w", row.Number, err)
		}
		if res.Title == "" {
			res.Title = im.title(row)
		}
		im.rep.add(row.Number, res)
		im.imp.Row(importkit.RowResult{Number: row.Number, ItemResult: res})
		if res.State == importkit.ItemRefused && im.failed != nil {
			if err := im.failed.write(row.Cells, problemsText(res.Problems)); err != nil {
				return err
			}
		}
		if im.rep.Rows%progressEvery == 0 {
			im.imp.Progress(i18n.T(ctx, "rows: @count", "@count", im.rep.Rows))
		}
	}
}

// title - what the row has for the title.
func (im *importer) title(row table.Row) string {
	for i, c := range im.columns {
		if c.target != nil && c.target.Name == importkit.TargetTitle {
			return strings.TrimSpace(row.Cells[i])
		}
	}
	return ""
}

// refused - a row skipped for text.
func refused(text string) importkit.ItemResult {
	return importkit.ItemResult{State: importkit.ItemRefused, Problems: []importkit.ItemProblem{{Text: text}}}
}

// row imports a row of the table.
func (im *importer) row(ctx context.Context, row table.Row) (importkit.ItemResult, error) {
	if row.Err != nil {
		return refused(i18n.ErrorText(ctx, row.Err)), nil
	}
	it := importkit.Item{Type: im.ct, Values: map[string][]string{}, ItemOptions: im.opts.ItemOptions}
	for i, c := range im.columns {
		if c.target != nil {
			it.Values[c.target.Name] = append(it.Values[c.target.Name], row.Cells[i])
		}
	}
	if im.key < 0 {
		return im.line(ctx, row, it)
	}
	return im.keyed(ctx, row, it)
}

// line imports a row known by its cells: once, what becomes of its item on
// the site is the site's.
func (im *importer) line(ctx context.Context, row table.Row, it importkit.Item) (importkit.ItemResult, error) {
	sum := sha256.Sum256([]byte(strings.Join(row.Cells, "\x00")))
	it.Kind, it.Key = kindLine, hex.EncodeToString(sum[:])
	im.lines[it.Key]++
	if n := im.lines[it.Key]; n > 1 {
		it.Key += "#" + strconv.Itoa(n)
	}
	id, ok := im.imp.Imported(it.Kind, it.Key)
	if !ok {
		return im.imp.SaveItem(ctx, it)
	}
	// With nothing to change it tells whether the item is there.
	res, err := im.imp.SaveItem(ctx, importkit.Item{Type: im.ct, ID: id})
	if err != nil || res.State != importkit.ItemGone || !im.opts.Recreate {
		return res, err
	}
	return im.imp.SaveItem(ctx, it)
}

// keyed imports a row known by its key: the item it made before, else one
// of the site with that key in its field, else a new one. Known by its
// address, the item there is the row's, whatever was made of it before; a
// row without one is a new item's, known by its cells.
func (im *importer) keyed(ctx context.Context, row table.Row, it importkit.Item) (importkit.ItemResult, error) {
	key := strings.TrimSpace(row.Cells[im.key])
	byPath := im.columns[im.key].target != nil && im.columns[im.key].target.Name == importkit.TargetPath
	if key == "" && byPath {
		return im.line(ctx, row, it)
	}
	if key == "" {
		return refused(i18n.T(ctx, "the key, \"@column\", is empty", "@column", im.columns[im.key].name)), nil
	}
	if first, ok := im.keys[fold(key)]; ok {
		// Among the rows not imported it goes without the key: brought again
		// as it is, the row would change the first one's item.
		row.Cells[im.key] = ""
		return refused(i18n.T(ctx, "the key \"@key\" is in row @row already", "@key", key, "@row", first)), nil
	}
	im.keys[fold(key)] = row.Number
	it.Kind, it.Key = kindRow, importkit.Key(key)
	if byPath {
		found, problem, err := im.find(ctx, key)
		if err != nil || problem != "" {
			return refused(problem), err
		}
		if it.ID = found; found != 0 {
			return im.imp.SaveItem(ctx, it)
		}
	}
	if id, ok := im.imp.Imported(it.Kind, it.Key); ok {
		it.ID = id
		res, err := im.imp.SaveItem(ctx, it)
		if err != nil || res.State != importkit.ItemGone {
			return res, err
		}
		// Deleted: added by hand since, perhaps.
		found, problem, err := im.find(ctx, key)
		if err != nil || problem != "" {
			return refused(problem), err
		}
		if found == 0 && !im.opts.Recreate {
			return res, nil
		}
		it.ID = found
		return im.imp.SaveItem(ctx, it)
	}
	found, problem, err := im.find(ctx, key)
	if err != nil || problem != "" {
		return refused(problem), err
	}
	it.ID = found
	return im.imp.SaveItem(ctx, it)
}

// find - the item of the site whose key column's target has the key: 0 -
// none; a problem - several have it.
func (im *importer) find(ctx context.Context, key string) (id int, problem string, err error) {
	target := im.columns[im.key].target
	if target == nil || !target.Finds {
		return 0, "", nil
	}
	ids, err := im.imp.FindItems(ctx, im.ct, target.Name, key)
	switch {
	case err != nil || len(ids) == 0:
		return 0, "", err
	case len(ids) == 1:
		return ids[0], "", nil
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.Itoa(id)
	}
	return 0, i18n.T(ctx, "several items of the site have \"@key\" (@ids): the row's one isn't known", "@key", key, "@ids", strings.Join(list, ", ")), nil
}

// failedRows - the rows not imported, written to a table of the same
// columns with one more, why: corrected, it is imported as any other.
type failedRows struct {
	file *os.File
	csv  *csv.Writer
}

// newFailedRows starts the file name for the rows of the table t in
// source, its columns' names written.
func newFailedRows(ctx context.Context, name, source string, t *table.Table) (*failedRows, error) {
	if there, err := os.Stat(name); err == nil {
		if own, err := os.Stat(source); err == nil && os.SameFile(there, own) {
			return nil, i18n.Errorf("The rows not imported can't be written over the table itself.")
		}
	}
	f, err := os.Create(name)
	if err != nil {
		return nil, fmt.Errorf("the rows not imported: %w", err)
	}
	// The mark tells a spreadsheet it is UTF-8.
	if _, err := io.WriteString(f, "\ufeff"); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("the rows not imported: %w", err)
	}
	r := &failedRows{file: f, csv: csv.NewWriter(f)}
	r.csv.Comma = t.Delimiter
	return r, r.write(t.Columns, i18n.T(ctx, "Why it wasn't imported"))
}

// write adds a row and why it wasn't imported.
func (r *failedRows) write(cells []string, why string) error {
	row := make([]string, 0, len(cells)+1)
	for _, cell := range append(cells[:len(cells):len(cells)], why) {
		row = append(row, table.Guard(cell))
	}
	if err := r.csv.Write(row); err != nil {
		return fmt.Errorf("the rows not imported: %w", err)
	}
	return nil
}

func (r *failedRows) close() error {
	r.csv.Flush()
	if err := errors.Join(r.csv.Error(), r.file.Close()); err != nil {
		return fmt.Errorf("the rows not imported: %w", err)
	}
	return nil
}
