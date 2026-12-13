// Package importrun - the imports run from the admin (importkit.Page): a
// source's file uploaded in parts, its dry run and its import in the
// background, one at a time on the site, and what came of them. What
// writes to the site is given to it (Config.Run - the importer).
package importrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/randtoken"
	"github.com/kosatka-cms/kosatka/pkg/textcut"
)

// Stage - where a source's import in the admin is.
type Stage string

// The stages: the file is uploaded, nothing run yet; a run under way;
// ended; failed; stopped by a person or with the site. The zero Stage -
// nothing yet.
const (
	StageUploaded Stage = "uploaded"
	StageRunning  Stage = "running"
	StageDone     Stage = "done"
	StageFailed   Stage = "failed"
	StageStopped  Stage = "stopped"
)

// State - a source's import in the admin: the file, the options, the last
// run. It is kept beside the file in the private files directory, so it
// outlives the process.
type State struct {
	Stage Stage `json:"stage"`
	// DryRun - the last run was one.
	DryRun bool `json:"dry_run"`
	// FileName, FileSize - the uploaded file, as its owner named it.
	FileName string `json:"file_name"`
	FileSize int    `json:"file_size"`
	// Options - the source's flags the last run had (Page.Options).
	Options map[string]string `json:"options"`
	// Columns - where the columns of a table go, as chosen on its page: the
	// targets' names by the columns' ("" - nowhere). nil - nothing is
	// chosen yet.
	Columns map[string]string `json:"columns"`
	// Started, Ended - the last run's times.
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	// Report - what the run wrote; Error - why it failed, for a person;
	// Detail - the error itself when that says nothing.
	Report string `json:"report"`
	Error  string `json:"error"`
	Detail string `json:"detail"`
	// Rows - what came of a table's rows; nil - the run told of none.
	Rows *Rows `json:"rows,omitempty"`

	// HasFile - the file is there: a run can read it. Progress - the last
	// line of the run under way.
	HasFile  bool   `json:"-"`
	Progress string `json:"-"`
}

// Checked - the dry run went well: the import may start.
func (s State) Checked() bool { return s.Stage == StageDone && s.DryRun }

// Unfinished - an import ended before its end: it may go on.
func (s State) Unfinished() bool {
	return !s.DryRun && (s.Stage == StageFailed || s.Stage == StageStopped)
}

// The errors of Runs, for the person at the page.
var (
	ErrRunning  = i18n.Errorf("An import is running: wait until it ends or stop it.")
	ErrNoFile   = i18n.Errorf("Choose the file to import.")
	ErrFileType = i18n.Errorf("The import doesn't take files of this type.")
	ErrTooBig   = i18n.Errorf("The file is too big.")
	ErrUpload   = i18n.Errorf("The upload was interrupted. Try again.")
	ErrUnready  = i18n.Errorf("Check the file first.")
	errStorage  = i18n.Errorf("The server can't write to its private files directory (files.private_dir).")
)

// MaxUpload - the largest file a source's page takes.
const MaxUpload = 2 << 30

// MaxPart - the largest part of a file Append takes.
const MaxPart = 8 << 20

// KeepUploads - how long a file nobody imported is kept (PurgeJob): an
// export has people's addresses in it.
const KeepUploads = 7 * 24 * time.Hour

// maxReport - the longest report kept.
const maxReport = 256 << 10

// The names in a source's directory: the uploaded file (with its
// extension after), an upload under way, the state.
const (
	fileBase  = "file"
	partName  = "upload.part"
	stateName = "state.json"
)

// Job - one run, as Config.Run gets it: the source's, as its flags were
// set, with its arguments; UserID - who started it (what has no author
// of its own is theirs).
type Job struct {
	Source importkit.Source
	Run    importkit.Runner
	Args   []string
	DryRun bool
	UserID int
	// Out - the report; OnProgress - the progress's lines.
	Out        io.Writer
	OnProgress func(line string)
	// OnRows, OnRow - how many rows the source's table has, what came of
	// each; OnRedirects - the redirects added from the old addresses, those
	// the site answers itself.
	OnRows      func(total int)
	OnRow       func(importkit.RowResult)
	OnRedirects func(added int, skipped []string)
}

// Config - what Runs works with.
type Config struct {
	// Check - whether the source may run now: its module on, the
	// database's migrations applied.
	Check func(ctx context.Context, src importkit.Source) error
	// Run runs the job; changed - whether it wrote to the site (an error
	// doesn't undo that).
	Run func(ctx context.Context, job Job) (changed bool, err error)
	// Open - an import of src that writes nothing, to read a table's
	// columns with (Columns, Sample).
	Open func(ctx context.Context, src importkit.Source, userID int) (importkit.Import, error)
	// OpenExport - an export of src, what it tells dropped.
	OpenExport func(ctx context.Context, src importkit.Source) (importkit.Export, error)
	// Dir - the directory of the files and the states: under the private
	// files directory, on this server's disk.
	Dir string
	// Refresh - the site takes what an import changed: the redirects, the
	// text formats, the blocks.
	Refresh func(ctx context.Context) error
	Logger  *slog.Logger
	// Now - the clock; nil - time.Now.
	Now func() time.Time
}

// Runs - the imports run from the admin (importkit.Page): each source's
// file, uploaded in parts, its dry run and its import in the background,
// one at a time on the site, with what came of them. New.
type Runs struct {
	cfg Config
	ctx context.Context

	mu sync.Mutex
	// uploads - the uploads under way, by source.
	uploads map[string]*upload
	active  *activeRun
	// stopped - the site is stopping: no run starts.
	stopped bool
	wg      sync.WaitGroup
	done    chan struct{}
}

// upload - a file being uploaded: received of size bytes so far.
type upload struct {
	id             string
	name           string
	size, received int64
}

// activeRun - the run under way.
type activeRun struct {
	source string
	state  State
	cancel context.CancelFunc
	// stopping - a person asked to stop it.
	stopping bool
}

// New - the admin's imports, running until ctx ends (Done): the run
// under way stops then.
func New(ctx context.Context, cfg Config) *Runs {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	r := &Runs{cfg: cfg, ctx: ctx, uploads: map[string]*upload{}, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		<-ctx.Done()
		r.mu.Lock()
		r.stopped = true
		r.mu.Unlock()
		r.wg.Wait()
	}()
	return r
}

// Done - closed once ctx ended and the run under way has.
func (r *Runs) Done() <-chan struct{} { return r.done }

// PageSource - the source name while it has a page in the admin and its
// module is on.
func PageSource(name string) (importkit.Source, bool) {
	src, ok := importkit.Lookup(name)
	return src, ok && src.Page != nil && service.ModuleEnabled(src.Module)
}

// State - where src's import is.
func (r *Runs) State(src importkit.Source) (State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state(src)
}

// state - State; r.mu is held.
func (r *Runs) state(src importkit.Source) (State, error) {
	if a := r.active; a != nil && a.source == src.Name {
		st := a.state
		if st.Rows != nil {
			rows := *st.Rows
			st.Rows = &rows
		}
		return st, nil
	}
	var st State
	data, err := os.ReadFile(filepath.Join(r.dir(src), stateName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return st, nil
	case err != nil:
		return st, fmt.Errorf("the import's state: %w", err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("the import's state: %w", err)
	}
	if st.Stage == StageRunning {
		// The process ended with it.
		st.Stage = StageStopped
	}
	if st.FileName != "" {
		_, err := os.Stat(r.file(src, st))
		st.HasFile = err == nil
	}
	return st, nil
}

// dir - src's directory.
func (r *Runs) dir(src importkit.Source) string { return filepath.Join(r.cfg.Dir, src.Name) }

// file - the path of src's uploaded file: not by its owner's name, but
// with its extension.
func (r *Runs) file(src importkit.Source, st State) string {
	return filepath.Join(r.dir(src), fileBase+extension(src, st.FileName))
}

// extension - which of the extensions src's page takes name ends with;
// "" - none or any taken.
func extension(src importkit.Source, name string) string {
	if src.Page == nil || src.Page.File == nil {
		return ""
	}
	name = strings.ToLower(name)
	for _, ext := range src.Page.File.Extensions {
		if strings.HasSuffix(name, ext) {
			return ext
		}
	}
	return ""
}

// save writes src's state; r.mu is held.
func (r *Runs) save(src importkit.Source, st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.dir(src), 0o700); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	// Whole or not at all: the process may stop meanwhile.
	tmp := filepath.Join(r.dir(src), stateName+".new")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	return os.Rename(tmp, filepath.Join(r.dir(src), stateName))
}

// Begin starts the upload of src's file - name, of size bytes; the ID its
// parts come with (Append). Another one of src under way is given up.
func (r *Runs) Begin(src importkit.Source, name string, size int64) (string, error) {
	name = baseName(name)
	if src.Page == nil || src.Page.File == nil || name == "" || size <= 0 {
		return "", ErrNoFile
	}
	if len(src.Page.File.Extensions) > 0 && extension(src, name) == "" {
		return "", ErrFileType
	}
	if size > MaxUpload {
		return "", ErrTooBig
	}
	id, err := randtoken.Generate(16)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil && r.active.source == src.Name {
		return "", ErrRunning
	}
	if err := os.MkdirAll(r.dir(src), 0o700); err != nil {
		return "", fmt.Errorf("%w: %w", errStorage, err)
	}
	if err := os.WriteFile(filepath.Join(r.dir(src), partName), nil, 0o600); err != nil {
		return "", fmt.Errorf("%w: %w", errStorage, err)
	}
	r.uploads[src.Name] = &upload{id: id, name: name, size: size}
	return id, nil
}

// Append adds the part of the upload id that starts at offset: how much
// of the file is there. A part sent again (its answer was lost) is
// written over itself. With the last one the file takes the place of the
// one before, and the import starts anew (StageUploaded).
func (r *Runs) Append(src importkit.Source, id string, offset int64, part []byte) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.uploads[src.Name]
	if u == nil || u.id != id || offset < 0 || offset > u.received || offset+int64(len(part)) > u.size {
		return 0, ErrUpload
	}
	if r.active != nil && r.active.source == src.Name {
		return 0, ErrRunning
	}
	path := filepath.Join(r.dir(src), partName)
	if err := writeAt(path, offset, part); err != nil {
		return u.received, fmt.Errorf("%w: %w", errStorage, err)
	}
	u.received = offset + int64(len(part))
	if u.received < u.size {
		return u.received, nil
	}
	delete(r.uploads, src.Name)
	old, err := r.state(src)
	if err != nil {
		return 0, err
	}
	if old.FileName != "" {
		if err := os.Remove(r.file(src, old)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
	}
	st := State{Stage: StageUploaded, FileName: u.name, FileSize: int(u.size), Options: old.Options}
	if src.Page.Table != nil {
		// How the file before was read is its own.
		st.Options = maps.Clone(old.Options)
		for _, o := range src.Page.Options {
			if o.Place == importkit.PlaceReading {
				delete(st.Options, o.Flag)
			}
		}
		if err := r.clearRows(src); err != nil {
			return 0, err
		}
	}
	if err := os.Rename(path, r.file(src, st)); err != nil {
		return 0, err
	}
	return u.received, r.save(src, st)
}

// writeAt writes part into the file at path from offset on (what was
// there after offset is dropped).
func writeAt(path string, offset int64, part []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := f.Truncate(offset); err != nil {
		return err
	}
	_, err = f.WriteAt(part, offset)
	return err
}

// Upload takes src's whole file at once (a form sent without a script):
// Begin and Append.
func (r *Runs) Upload(src importkit.Source, name string, size int64, file io.Reader) error {
	id, err := r.Begin(src, name, size)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for offset := int64(0); offset < size; {
		n, err := io.ReadFull(file, buf[:min(size-offset, int64(len(buf)))])
		if err != nil {
			return fmt.Errorf("%w: %w", ErrUpload, err)
		}
		if offset, err = r.Append(src, id, offset, buf[:n]); err != nil {
			return err
		}
	}
	return nil
}

// Reset forgets src's import: its file, its options, its report. What it
// brought to the site stays, and where the columns of the tables went.
func (r *Runs) Reset(src importkit.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil && r.active.source == src.Name {
		return ErrRunning
	}
	delete(r.uploads, src.Name)
	return forget(r.dir(src))
}

// forget deletes what is in a source's directory but the choices made for
// its tables.
func forget(dir string) error {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range files {
		if f.Name() != choicesName {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, f.Name())))
		}
	}
	return errors.Join(errs...)
}

// OptionValue - an option of a source's page with its value: the last
// run's, else the flag's default (Default).
type OptionValue struct {
	importkit.Option
	Value, Default string
}

// Options - the options of src's page with their values in st.
func Options(src importkit.Source, st State) []OptionValue {
	fs, _ := newFlags(src)
	var out []OptionValue
	for _, o := range src.Page.Options {
		f := fs.Lookup(o.Flag)
		if f == nil {
			// The source has no such flag: its own mistake, told by Start.
			continue
		}
		if o.Kind == "" {
			o.Kind = importkit.OptionText
		}
		v := OptionValue{Option: o, Value: f.DefValue, Default: f.DefValue}
		if set, ok := st.Options[o.Flag]; ok {
			v.Value = set
		}
		out = append(out, v)
	}
	return out
}

// newFlags - src's own flags and the run they configure.
func newFlags(src importkit.Source) (*flag.FlagSet, importkit.Runner) {
	fs := flag.NewFlagSet(src.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs, src.New(fs)
}

// StartConfig - a run a person starts (Runs.Start).
type StartConfig struct {
	DryRun bool
	// Options - the source's flags by name; only those its page asks for
	// count. nil - the last run's.
	Options map[string]string
	// Columns - where the columns of a table go (State.Columns); nil - the
	// last run's.
	Columns map[string]string
	// UserID - who starts it: what has no author of its own is theirs;
	// Lang - the report's language.
	UserID int
	Lang   string
}

// Start starts a run of src in the background: its dry run, or - once
// that went well (or to go on after one that didn't end) - its import.
func (r *Runs) Start(ctx context.Context, src importkit.Source, cfg StartConfig) error {
	if err := r.cfg.Check(ctx, src); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil || r.stopped {
		return ErrRunning
	}
	st, err := r.state(src)
	if err != nil {
		return err
	}
	var args []string
	if src.Page.File != nil {
		if !st.HasFile {
			return ErrNoFile
		}
		args = []string{r.file(src, st)}
	}
	if !cfg.DryRun && !st.Checked() && !st.Unfinished() {
		return ErrUnready
	}
	if cfg.Options != nil {
		st.Options = mergeOptions(src, st.Options, cfg.Options)
	}
	if cfg.Columns != nil {
		st.Columns = cfg.Columns
	}
	fs, run := newFlags(src)
	for _, o := range src.Page.Options {
		v, ok := st.Options[o.Flag]
		if !ok {
			continue
		}
		if err := fs.Set(o.Flag, v); err != nil {
			return fmt.Errorf("%w: %w", i18n.Errorf("A wrong value: @option.", "@option", i18n.T(ctx, o.Label)), err)
		}
	}
	if err := r.tableFlags(src, st, fs.Set); err != nil {
		return err
	}
	if src.Page.Table != nil {
		if err := r.clearRows(src); err != nil {
			return err
		}
		if err := r.remember(src, st); err != nil {
			return err
		}
	}
	st.Stage, st.DryRun, st.Rows = StageRunning, cfg.DryRun, nil
	st.Started, st.Ended = r.cfg.Now(), time.Time{}
	st.Report, st.Error, st.Detail, st.Progress = "", "", "", ""
	if err := r.save(src, st); err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(i18n.WithLang(r.ctx, cfg.Lang))
	a := &activeRun{source: src.Name, state: st, cancel: cancel}
	r.active = a
	r.wg.Add(1)
	r.cfg.Logger.Info("import started", "source", src.Name, "dry_run", cfg.DryRun, "user_id", cfg.UserID)
	go func() {
		defer r.wg.Done()
		defer cancel()
		report, err := r.run(runCtx, a, src, run, args, cfg)
		r.end(runCtx, a, src, report, err)
	}()
	return nil
}

// Stop asks src's run under way to stop: it ends with the item it is at.
func (r *Runs) Stop(src importkit.Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a := r.active; a != nil && a.source == src.Name {
		a.stopping = true
		a.cancel()
	}
}

// run runs the import a: its report.
func (r *Runs) run(ctx context.Context, a *activeRun, src importkit.Source, run importkit.Runner, args []string, cfg StartConfig) (report string, err error) {
	var out bytes.Buffer
	defer func() {
		if p := recover(); p != nil {
			r.cfg.Logger.Error("an import panicked", "source", src.Name, "panic", p, "stack", string(debug.Stack()))
			report, err = out.String(), fmt.Errorf("panic: %v", p)
		}
	}()
	told := &rowsLog{dir: r.dir(src), files: map[string]*rowsFile{}}
	defer func() {
		if err := told.close(); err != nil {
			r.cfg.Logger.Error("keeping what came of a table's rows", "source", src.Name, "error", err)
		}
	}()
	changed, err := r.cfg.Run(ctx, Job{
		Source: src, Run: run, Args: args, DryRun: cfg.DryRun, UserID: cfg.UserID, Out: &out,
		OnProgress: func(line string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			// A table's progress is its rows (OnRow).
			if a.state.Rows == nil || a.state.Rows.Total == 0 {
				a.state.Progress = line
			}
		},
		OnRows: func(total int) { r.told(a, func(rows *Rows) { rows.Total = total }) },
		OnRow: func(row importkit.RowResult) {
			var kinds []string
			r.told(a, func(rows *Rows) { kinds, a.state.Progress = rows.add(row), row.Title })
			for _, kind := range kinds {
				told.write(kind, row)
			}
		},
		OnRedirects: func(added int, skipped []string) {
			if src.Page.Table != nil {
				r.told(a, func(rows *Rows) {
					rows.Redirects, rows.NoRedirect, rows.NoRedirectCount = added, skipped[:min(len(skipped), maxNamed)], len(skipped)
				})
			}
		},
	})
	if changed && r.cfg.Refresh != nil {
		if rerr := r.cfg.Refresh(context.WithoutCancel(ctx)); rerr != nil {
			// The site takes the rest at its next restart.
			r.cfg.Logger.Error("refreshing the site after an import", "source", src.Name, "error", rerr)
		}
	}
	return out.String(), err
}

// told changes what the run a told of its rows.
func (r *Runs) told(a *activeRun, change func(rows *Rows)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a.state.Rows == nil {
		a.state.Rows = &Rows{}
	}
	change(a.state.Rows)
}

// end keeps what came of the run a.
func (r *Runs) end(ctx context.Context, a *activeRun, src importkit.Source, report string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := a.state
	st.Ended, st.Progress = r.cfg.Now(), ""
	if len(report) > maxReport {
		report = strings.ToValidUTF8(report[:maxReport], "") + "\n…"
	}
	st.Report = report
	log := r.cfg.Logger.With("source", src.Name, "dry_run", st.DryRun)
	switch {
	case err == nil:
		st.Stage = StageDone
		log.Info("import ended")
	case ctx.Err() != nil:
		st.Stage = StageStopped
		log.Info("import stopped", "by_user", a.stopping)
	default:
		st.Stage = StageFailed
		if i18n.IsUserError(err) {
			// The file or the settings, not the site.
			st.Error = i18n.ErrorText(ctx, err)
			log.Warn("import refused", "error", err)
		} else {
			st.Detail = err.Error()
			log.Error("import failed", "error", err)
		}
	}
	if st.Stage == StageDone && !st.DryRun && st.HasFile {
		// Imported: the people's addresses in it needn't stay.
		if err := os.Remove(r.file(src, st)); err != nil {
			log.Error("deleting the imported file", "error", err)
		} else {
			st.HasFile = false
		}
	}
	if err := r.save(src, st); err != nil {
		log.Error("saving the import's state", "error", err)
	}
	r.active = nil
}

// PurgeJob - the job deleting the files uploaded and not imported for
// KeepUploads.
func (r *Runs) PurgeJob() service.Job {
	return service.Job{Name: "import-uploads", Every: time.Hour, Run: func(context.Context) error { return r.purge() }}
}

// purge deletes the files kept longer than KeepUploads, and the state of
// an import that never began with them (a begun one's report stays).
func (r *Runs) purge() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	dirs, err := os.ReadDir(r.cfg.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, d := range dirs {
		if !d.IsDir() || (r.active != nil && r.active.source == d.Name()) {
			continue
		}
		errs = append(errs, r.purgeSource(d.Name()))
	}
	return errors.Join(errs...)
}

// purgeSource - purge for the source name (its module may be gone).
func (r *Runs) purgeSource(name string) error {
	dir := filepath.Join(r.cfg.Dir, name)
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	old := false
	for _, f := range files {
		uploaded := strings.HasPrefix(f.Name(), fileBase)
		if f.Name() != partName && f.Name() != failedName && !strings.HasPrefix(f.Name(), rowsPrefix) && !uploaded {
			continue
		}
		info, err := f.Info()
		if err != nil {
			return err
		}
		if r.cfg.Now().Sub(info.ModTime()) < KeepUploads {
			continue
		}
		old = old || uploaded
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
	}
	if !old {
		return nil
	}
	var st State
	data, err := os.ReadFile(filepath.Join(dir, stateName))
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil || st.Stage == StageUploaded || st.DryRun {
		return forget(dir)
	}
	return nil
}

// FormOptions - the values of the options a page's form sent, by flag: what
// form gives for each (a switch not sent - off). A table's form has those
// of some places only.
func FormOptions(src importkit.Source, form func(name string) string, places ...importkit.OptionPlace) map[string]string {
	out := map[string]string{}
	for _, o := range src.Page.Options {
		if src.Page.Table != nil && !slices.Contains(places, o.Place) {
			continue
		}
		v := form(o.Flag)
		if o.Kind == importkit.OptionSwitch {
			v = map[bool]string{true: "true", false: "false"}[v == "1"]
		}
		out[o.Flag] = v
	}
	return out
}

// baseName - the name of an uploaded file without the directories a
// browser or a script may send.
func baseName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return textcut.Runes(strings.TrimSpace(name), 200)
}
