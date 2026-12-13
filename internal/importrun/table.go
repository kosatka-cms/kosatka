package importrun

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// The imports whose file is a table (importkit.TablePage): where its
// columns go - kept for the next table of the same kind - and what came of
// each of its rows.

// The names in a source's directory of what is kept for a table: the rows
// told by the last run, a file for each kind ("rows-new.jsonl"); those not
// imported, a table to correct; the choices made for the earlier tables.
const (
	rowsPrefix  = "rows-"
	rowsSuffix  = ".jsonl"
	failedName  = "failed.csv"
	choicesName = "choices.json"
)

// RowsWarned - the kind of the rows imported without something (a picture
// that couldn't be downloaded); the other kinds are the states of the
// items (importkit.ItemNew…).
const RowsWarned = "warned"

// rowKinds - the kinds of rows a run lists; those with nothing to change
// are only counted.
var rowKinds = []string{string(importkit.ItemNew), string(importkit.ItemChanged), string(importkit.ItemRefused), string(importkit.ItemGone), RowsWarned}

// maxNamed - how many of the terms added, of the old addresses left without
// a redirect are named.
const maxNamed = 30

// maxRemembered - how many columns' places are kept for a kind of tables.
const maxRemembered = 500

// Rows - what came of a table's rows: how many there are (0 - not told)
// and how many are done, how many of them of each kind.
type Rows struct {
	Total int `json:"total"`
	Done  int `json:"done"`
	New   int `json:"new"`
	// Drafts - the new ones that aren't published.
	Drafts  int `json:"drafts"`
	Changed int `json:"changed"`
	Same    int `json:"same"`
	Refused int `json:"refused"`
	Gone    int `json:"gone"`
	Warned  int `json:"warned"`
	// Files - the files downloaded; Terms - the terms added (the first
	// maxNamed), TermCount - how many.
	Files     int      `json:"files"`
	Terms     []string `json:"terms"`
	TermCount int      `json:"term_count"`
	// Redirects - the redirects added from the old addresses; NoRedirect -
	// the old addresses the site answers itself (the first maxNamed),
	// NoRedirectCount - how many.
	Redirects       int      `json:"redirects"`
	NoRedirect      []string `json:"no_redirect"`
	NoRedirectCount int      `json:"no_redirect_count"`
}

// Writes - how many of the rows change the site.
func (r Rows) Writes() int { return r.New + r.Changed }

// add counts a row: the kinds it is listed under.
func (r *Rows) add(row importkit.RowResult) []string {
	r.Done++
	var kinds []string
	switch row.State {
	case importkit.ItemNew:
		r.New++
		if !row.Published {
			r.Drafts++
		}
	case importkit.ItemChanged:
		r.Changed++
	case importkit.ItemSame:
		r.Same++
	case importkit.ItemRefused:
		r.Refused++
	case importkit.ItemGone:
		r.Gone++
	}
	if slices.Contains(rowKinds, string(row.State)) {
		kinds = append(kinds, string(row.State))
	}
	if len(row.Warnings) > 0 && row.State != importkit.ItemRefused {
		r.Warned++
		kinds = append(kinds, RowsWarned)
	}
	r.Files += row.Files
	r.TermCount += len(row.NewTerms)
	r.Terms = append(r.Terms, row.NewTerms[:min(len(row.NewTerms), maxNamed-len(r.Terms))]...)
	return kinds
}

// rowsLog - the rows of a run being written, a file for each kind.
type rowsLog struct {
	dir   string
	files map[string]*rowsFile
	// err - the first failure: the rows after it aren't written.
	err error
}

type rowsFile struct {
	file *os.File
	out  *bufio.Writer
}

func (l *rowsLog) write(kind string, row importkit.RowResult) {
	if l.err != nil {
		return
	}
	f := l.files[kind]
	if f == nil {
		file, err := os.OpenFile(filepath.Join(l.dir, rowsPrefix+kind+rowsSuffix), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			l.err = err
			return
		}
		f = &rowsFile{file: file, out: bufio.NewWriter(file)}
		l.files[kind] = f
	}
	data, err := json.Marshal(row)
	if err == nil {
		_, err = f.out.Write(append(data, '\n'))
	}
	l.err = err
}

func (l *rowsLog) close() error {
	errs := []error{l.err}
	for _, f := range l.files {
		errs = append(errs, f.out.Flush(), f.file.Close())
	}
	return errors.Join(errs...)
}

// Rows - the rows of the kind the last run of src told, limit of them from
// the one at from on; more - there are others after them. None while a run
// is under way.
func (r *Runs) Rows(src importkit.Source, kind string, from, limit int) (rows []importkit.RowResult, more bool, err error) {
	if !slices.Contains(rowKinds, kind) {
		return nil, false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil && r.active.source == src.Name {
		return nil, false, nil
	}
	f, err := os.Open(filepath.Join(r.dir(src), rowsPrefix+kind+rowsSuffix))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	in := bufio.NewReaderSize(f, 64<<10)
	for i := 0; ; i++ {
		line, err := in.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return rows, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if i < from {
			continue
		}
		if len(rows) == limit {
			return rows, true, nil
		}
		var row importkit.RowResult
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, false, fmt.Errorf("the import's rows: %w", err)
		}
		rows = append(rows, row)
	}
}

// Failed opens the table of the rows the last run of src didn't import;
// its name is the uploaded file's, "-not-imported" added. nil - there is
// none.
func (r *Runs) Failed(src importkit.Source) (file *os.File, name string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, err := r.state(src)
	if err != nil || st.Rows == nil || st.Rows.Refused == 0 || st.Stage == StageRunning {
		return nil, "", err
	}
	file, err = os.Open(filepath.Join(r.dir(src), failedName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	name = st.FileName
	if ext := extension(src, name); ext != "" {
		name = name[:len(name)-len(ext)]
	}
	return file, name + "-not-imported.csv", nil
}

// clearRows deletes what is kept of the last run's rows; r.mu is held.
func (r *Runs) clearRows(src importkit.Source) error {
	errs := []error{os.Remove(filepath.Join(r.dir(src), failedName))}
	for _, kind := range rowKinds {
		errs = append(errs, os.Remove(filepath.Join(r.dir(src), rowsPrefix+kind+rowsSuffix)))
	}
	return errors.Join(slices.DeleteFunc(errs, func(err error) bool { return errors.Is(err, os.ErrNotExist) })...)
}

// --- The columns ---

// choices - what was chosen for a kind of tables: the settings, the
// columns' places.
type choices struct {
	Options map[string]string `json:"options"`
	Columns map[string]string `json:"columns"`
}

// tableKind - the kind of the tables the options are for: what was asked
// for with the file.
func tableKind(src importkit.Source, options map[string]string) string {
	var parts []string
	for _, o := range src.Page.Options {
		if o.Place == importkit.PlaceFile {
			parts = append(parts, o.Flag+"="+options[o.Flag])
		}
	}
	return strings.Join(parts, " ")
}

// remembered - the choices made for the kinds of src's tables.
func (r *Runs) remembered(src importkit.Source) (map[string]choices, error) {
	out := map[string]choices{}
	data, err := os.ReadFile(filepath.Join(r.dir(src), choicesName))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		return nil, fmt.Errorf("the choices made for the earlier tables: %w", err)
	}
	return out, nil
}

// remember keeps st's choices for the next table of its kind; r.mu is
// held.
func (r *Runs) remember(src importkit.Source, st State) error {
	all, err := r.remembered(src)
	if err != nil {
		return err
	}
	kind := tableKind(src, st.Options)
	kept := choices{Options: map[string]string{}, Columns: all[kind].Columns}
	for _, o := range src.Page.Options {
		if v, ok := st.Options[o.Flag]; ok && o.Place == importkit.PlaceSettings {
			kept.Options[o.Flag] = v
		}
	}
	if kept.Columns == nil || len(kept.Columns)+len(st.Columns) > maxRemembered {
		kept.Columns = map[string]string{}
	}
	maps.Copy(kept.Columns, st.Columns)
	all[kind] = kept
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(r.dir(src), choicesName), data, 0o600); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	return nil
}

// ChooseKind keeps the options asked for with the table (PlaceFile): the
// columns' step is next, its choices those made for the last table of the
// kind.
func (r *Runs) ChooseKind(src importkit.Source, options map[string]string) error {
	return r.choose(src, func(st *State) error {
		next := map[string]string{}
		for _, o := range src.Page.Options {
			if o.Place == importkit.PlaceFile {
				next[o.Flag] = strings.TrimSpace(options[o.Flag])
			} else if v, ok := st.Options[o.Flag]; ok && o.Place == importkit.PlaceReading {
				next[o.Flag] = v
			}
		}
		if st.Columns != nil && tableKind(src, next) == tableKind(src, st.Options) {
			// The same file and kind: what was chosen stays.
			return nil
		}
		all, err := r.remembered(src)
		if err != nil {
			return err
		}
		kept := all[tableKind(src, next)]
		maps.Copy(next, kept.Options)
		st.Options, st.Columns = next, kept.Columns
		if st.Columns == nil {
			st.Columns = map[string]string{}
		}
		return nil
	})
}

// ChooseColumns keeps the choices of the columns' step - the options by
// flag, the columns' places - without a check: the table is read anew with
// them.
func (r *Runs) ChooseColumns(src importkit.Source, options, columns map[string]string) error {
	return r.choose(src, func(st *State) error {
		st.Options, st.Columns = mergeOptions(src, st.Options, options), columns
		return nil
	})
}

// choose changes the choices of src's import: what was checked before
// doesn't hold any more.
func (r *Runs) choose(src importkit.Source, change func(st *State) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil && r.active.source == src.Name {
		return ErrRunning
	}
	st, err := r.state(src)
	if err != nil {
		return err
	}
	if !st.HasFile {
		return ErrNoFile
	}
	if err := change(&st); err != nil {
		return err
	}
	st.Stage, st.DryRun = StageUploaded, false
	st.Report, st.Error, st.Detail, st.Rows = "", "", "", nil
	return r.save(src, st)
}

// mergeOptions - the page's options of src as they were with those given
// over them.
func mergeOptions(src importkit.Source, old, given map[string]string) map[string]string {
	out := map[string]string{}
	for _, o := range src.Page.Options {
		if v, ok := given[o.Flag]; ok {
			out[o.Flag] = strings.TrimSpace(v)
		} else if v, ok := old[o.Flag]; ok {
			out[o.Flag] = v
		}
	}
	return out
}

// Columns reads src's uploaded table as its options say: its columns and
// where they go.
func (r *Runs) Columns(ctx context.Context, src importkit.Source, userID int) (*importkit.TableColumns, error) {
	r.mu.Lock()
	st, err := r.state(src)
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !st.HasFile {
		return nil, ErrNoFile
	}
	imp, err := r.cfg.Open(ctx, src, userID)
	if err != nil {
		return nil, err
	}
	options := map[string]string{}
	for _, o := range Options(src, st) {
		options[o.Flag] = o.Value
	}
	return src.Page.Table.Read(ctx, imp, importkit.TableInput{Path: r.file(src, st), Options: options, Columns: st.Columns})
}

// Sample - a table to fill in for the options (TablePage.Sample).
func (r *Runs) Sample(ctx context.Context, src importkit.Source, userID int, options map[string]string) (name string, data []byte, err error) {
	imp, err := r.cfg.Open(ctx, src, userID)
	if err != nil {
		return "", nil, err
	}
	return src.Page.Table.Sample(ctx, imp, options)
}

// tableFlags - the flags a run of a table has besides the page's options:
// the columns' places, the file of the rows not imported.
func (r *Runs) tableFlags(src importkit.Source, st State, set func(name, value string) error) error {
	t := src.Page.Table
	if t == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(st.Columns)) {
		if err := set(t.Map, name+"="+st.Columns[name]); err != nil {
			return err
		}
	}
	if t.Failed == "" {
		return nil
	}
	return set(t.Failed, filepath.Join(r.dir(src), failedName))
}

// FormColumns - the columns' places a page's form sent: the names and the
// targets in the same order.
func FormColumns(names, targets []string) map[string]string {
	out := map[string]string{}
	for i, name := range names {
		if i < len(targets) && name != "" {
			out[name] = targets[i]
		}
	}
	return out
}
