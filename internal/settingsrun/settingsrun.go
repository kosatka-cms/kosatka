// Package settingsrun - a file of settings moved to the site in the admin:
// the uploaded file, its comparison with the site, applying it in the
// background and what came of it (internal/transfer does the work).
package settingsrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/audit"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/randtoken"
	"github.com/kosatka-cms/kosatka/pkg/textcut"
)

// Stage - where the transfer is.
type Stage string

// The stages: the file is uploaded and not applied; it is being applied;
// applied; nothing is applied - for an error, or the site stopped
// meanwhile. The zero Stage - no file yet.
const (
	StageUploaded Stage = "uploaded"
	StageRunning  Stage = "running"
	StageDone     Stage = "done"
	StageFailed   Stage = "failed"
	StageStopped  Stage = "stopped"
)

// Refused - a thing of the file that wasn't applied and why, in the
// language of who applied it.
type Refused struct {
	Kind     transfer.Kind `json:"kind"`
	Name     string        `json:"name"`
	Label    string        `json:"label"`
	Problems []string      `json:"problems"`
}

// Title - what people call the thing.
func (r Refused) Title() string {
	if r.Label != "" {
		return r.Label
	}
	return r.Name
}

// State - the file and what came of applying it last. It is kept beside
// the file in the private files directory, so it outlives the process.
type State struct {
	Stage Stage `json:"stage"`
	// ID - of this very upload: a page of another one applies nothing.
	ID string `json:"id"`
	// FileName, FileSize - the file as its owner named it, Uploaded - when;
	// Engine - the version that wrote it, Sections - those it has.
	FileName string    `json:"file_name"`
	FileSize int       `json:"file_size"`
	Uploaded time.Time `json:"uploaded"`
	Engine   string    `json:"engine"`
	Sections []string  `json:"sections"`

	// Started, Ended - the last run's times, Chosen - the sections it took.
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	Chosen  []string  `json:"chosen"`
	// Applied - how many changes were made, Refused - what couldn't be
	// (RefusedCount - how many: the list has no more than maxRefused).
	Applied      int       `json:"applied"`
	Refused      []Refused `json:"refused"`
	RefusedCount int       `json:"refused_count"`
	// RolesLeft - the file has roles, which weren't taken.
	RolesLeft bool `json:"roles_left"`
	// LeftOut - what the file couldn't have: left to do by hand.
	LeftOut []transfer.LeftOut `json:"left_out"`
	// Before - the file with the settings as they were (Runs.Before).
	Before string `json:"before"`
	// Error - why nothing was applied, for a person; Detail - the error
	// itself when that says nothing.
	Error  string `json:"error"`
	Detail string `json:"detail"`

	// HasFile - the file is there: it can be compared and applied.
	HasFile bool `json:"-"`
	// Done, Total - how many of the changes the run under way has made.
	Done  int `json:"-"`
	Total int `json:"-"`
}

// Last - when the last run ended; started, if the site stopped with it.
func (s State) Last() time.Time {
	if s.Ended.IsZero() {
		return s.Started
	}
	return s.Ended
}

// Has - the file has the section.
func (s State) Has(section string) bool { return slices.Contains(s.Sections, section) }

// The errors of Runs, for the person at the page.
var (
	ErrRunning = i18n.Errorf("The settings are being applied: wait until it ends.")
	ErrNoFile  = i18n.Errorf("Choose the file with the settings.")
	ErrUpload  = i18n.Errorf("The upload was interrupted. Try again.")
	ErrOther   = i18n.Errorf("Another file has been uploaded since: look at what it would change.")
	ErrNothing = i18n.Errorf("There is nothing to apply in the chosen sections.")
	errStorage = i18n.Errorf("The server can't write to its private files directory (files.private_dir).")
)

// PagePath - the page in the admin.
const PagePath = "/admin/config/settings-transfer"

const (
	// KeepFile - how long the uploaded file is kept (PurgeJob).
	KeepFile = 7 * 24 * time.Hour
	// keepBefore - how many files with the settings as they were are kept.
	keepBefore = 10
	// maxRefused - the longest list of what wasn't applied kept.
	maxRefused = 1000
)

// The names in the directory: the uploaded file, the state, the settings
// as they were (with the time after).
const (
	fileName     = "file.yaml"
	stateName    = "state.json"
	beforePrefix = "before-"
)

// Config - what Runs works with.
type Config struct {
	// Dir - the directory of the files and the state: under the private
	// files directory, on this server's disk.
	Dir string
	// Site - the site the file is for. A new one each time: it keeps what
	// it has read.
	Site func() *transfer.Site
	// Refresh - the site takes the settings as the database has them now;
	// styles - the image styles that changed. After an error too: the
	// services change what the process keeps before the database does.
	Refresh func(ctx context.Context, styles []string) error
	Logger  *slog.Logger
	// Now - the clock; nil - time.Now.
	Now func() time.Time
}

// Runs - the transfer in the admin: one file at a time, applied in the
// background. New.
type Runs struct {
	cfg Config
	ctx context.Context

	mu sync.Mutex
	// active - the state of the run under way; nil - none.
	active *State
	// stopped - the site is stopping: no run starts.
	stopped bool
	wg      sync.WaitGroup
	done    chan struct{}
}

// New - the transfer, running until ctx ends (Done): what is being applied
// then is undone.
func New(ctx context.Context, cfg Config) *Runs {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	r := &Runs{cfg: cfg, ctx: ctx, done: make(chan struct{})}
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

// State - where the transfer is.
func (r *Runs) State() (State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state()
}

// state - State; r.mu is held.
func (r *Runs) state() (State, error) {
	if r.active != nil {
		return *r.active, nil
	}
	var st State
	data, err := os.ReadFile(r.path(stateName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return st, nil
	case err == nil:
		err = json.Unmarshal(data, &st)
	}
	if err != nil {
		return State{}, fmt.Errorf("the state of the settings transfer: %w", err)
	}
	if st.Stage == StageRunning {
		// The process ended with it, and the database undid it.
		st.Stage = StageStopped
	}
	_, err = os.Stat(r.path(fileName))
	st.HasFile = err == nil
	return st, nil
}

func (r *Runs) path(name string) string { return filepath.Join(r.cfg.Dir, name) }

// save writes the state; r.mu is held.
func (r *Runs) save(st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return r.write(stateName, data)
}

// write writes a file of the directory whole or not at all: the process may
// stop meanwhile.
func (r *Runs) write(name string, data []byte) error {
	if err := os.MkdirAll(r.cfg.Dir, 0o700); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	tmp := r.path(name + ".new")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	return os.Rename(tmp, r.path(name))
}

// Upload takes a file of settings, name - its owner's name for it. One that
// can't be read is refused, the file there was stays.
func (r *Runs) Upload(name string, file io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(file, transfer.MaxSize+1))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUpload, err)
	}
	if len(data) == 0 {
		return ErrNoFile
	}
	f, err := transfer.Parse(data)
	if err != nil {
		return err
	}
	id, err := randtoken.Generate(16)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil {
		return ErrRunning
	}
	if err := r.write(fileName, data); err != nil {
		return err
	}
	return r.save(State{
		Stage: StageUploaded, ID: id, FileName: baseName(name), FileSize: len(data), Uploaded: r.cfg.Now(),
		Engine: f.Engine, Sections: f.OwnSections(),
	})
}

// baseName - the name of an uploaded file without the directories a browser
// or a script may send.
func baseName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if name = textcut.Runes(strings.TrimSpace(name), 200); name == "" {
		name = fileName
	}
	return name
}

// file - the uploaded file with its state; ErrNoFile - there is none. r.mu
// is held.
func (r *Runs) file() (*transfer.File, State, error) {
	st, err := r.state()
	if err != nil {
		return nil, st, err
	}
	if !st.HasFile {
		return nil, st, ErrNoFile
	}
	data, err := os.ReadFile(r.path(fileName))
	if err != nil {
		return nil, st, err
	}
	f, err := transfer.Parse(data)
	return f, st, err
}

// Read - the site's settings as a file (transfer.Site.Read).
func (r *Runs) Read(ctx context.Context, opts transfer.ReadOptions) (*transfer.File, error) {
	return r.cfg.Site().Read(ctx, opts)
}

// Compare tells what applying the sections of the uploaded file would
// change (none - every one but the roles).
func (r *Runs) Compare(ctx context.Context, sections []string) (*transfer.Plan, State, error) {
	r.mu.Lock()
	f, st, err := r.file()
	r.mu.Unlock()
	if err != nil {
		return nil, st, err
	}
	plan, err := r.cfg.Site().Compare(ctx, f, transfer.Options{Sections: sections})
	return plan, st, err
}

// StartConfig - what a person applies: ID and Fingerprint - of the file and
// of its comparison they saw (State.ID, Plan.Fingerprint), Sections - those
// chosen; UserID - who it is: new things are created as theirs; Lang -
// their language.
type StartConfig struct {
	ID          string
	Fingerprint string
	Sections    []string
	UserID      int
	Lang        string
}

// Start applies the uploaded file in the background. ctx - the request's:
// who acts is taken from it.
func (r *Runs) Start(ctx context.Context, cfg StartConfig) error {
	if len(cfg.Sections) == 0 {
		return ErrNothing
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil || r.stopped {
		return ErrRunning
	}
	f, st, err := r.file()
	if err != nil {
		return err
	}
	if st.ID != cfg.ID {
		return ErrOther
	}
	st.Stage, st.Started, st.Ended, st.Chosen = StageRunning, r.cfg.Now(), time.Time{}, cfg.Sections
	st.Applied, st.Refused, st.RefusedCount, st.RolesLeft, st.LeftOut = 0, nil, 0, false, nil
	st.Before, st.Error, st.Detail = "", "", ""
	if err := r.save(st); err != nil {
		return err
	}
	runCtx := audit.WithActor(i18n.WithLang(r.ctx, cfg.Lang), audit.ActorFrom(ctx))
	r.active = &st
	r.wg.Add(1)
	r.cfg.Logger.Info("applying settings", "file", st.FileName, "sections", cfg.Sections, "user_id", cfg.UserID)
	go func() {
		defer r.wg.Done()
		plan, before, err := r.apply(runCtx, f, cfg)
		r.end(runCtx, plan, before, err)
	}()
	return nil
}

// apply applies f, the settings as they are saved first: before - the name
// of their file.
func (r *Runs) apply(ctx context.Context, f *transfer.File, cfg StartConfig) (plan *transfer.Plan, before string, err error) {
	defer func() {
		if p := recover(); p != nil {
			r.cfg.Logger.Error("applying settings panicked", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	site := r.cfg.Site()
	now, err := site.Read(ctx, transfer.ReadOptions{AllTerms: true})
	if err != nil {
		return nil, "", err
	}
	path, err := now.WriteBefore(r.path(beforePrefix), r.cfg.Now())
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", errStorage, err)
	}
	before = filepath.Base(path)
	var styles []string
	defer func() {
		// Whole, even if the site is stopping: the settings are there.
		if rerr := r.cfg.Refresh(context.WithoutCancel(ctx), styles); rerr != nil {
			// The site takes the rest at its next restart.
			r.cfg.Logger.Error("refreshing the site after its settings were applied", "error", rerr)
		}
	}()
	plan, err = site.Apply(ctx, f, transfer.Options{
		Sections: cfg.Sections, User: cfg.UserID, Fingerprint: cfg.Fingerprint,
		Progress: func(done, total int) {
			r.mu.Lock()
			r.active.Done, r.active.Total = done, total
			r.mu.Unlock()
		},
	})
	if err != nil {
		return nil, before, err
	}
	styles = plan.ImageStyles()
	return plan, before, nil
}

// end keeps what came of the run under way.
func (r *Runs) end(ctx context.Context, plan *transfer.Plan, before string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := *r.active
	st.Ended = r.cfg.Now()
	switch {
	case err == nil:
		st.Stage, st.Before = StageDone, before
		st.Applied, st.LeftOut = plan.Applicable(), plan.LeftOut
		st.RolesLeft = st.Has(transfer.SectionRoles) && !slices.Contains(st.Chosen, transfer.SectionRoles)
		for _, c := range plan.Changes {
			if len(c.Problems) == 0 {
				continue
			}
			if st.RefusedCount++; st.RefusedCount <= maxRefused {
				st.Refused = append(st.Refused, Refused{Kind: c.Kind, Name: c.Name, Label: c.Label, Problems: c.Problems.Texts(ctx)})
			}
		}
		sections := make([]string, len(st.Chosen))
		for i, s := range st.Chosen {
			sections[i] = transfer.SectionLabel(ctx, s)
		}
		audit.Record(ctx, audit.Action{
			Type:   audit.SettingsApply,
			Object: audit.Object{Kind: audit.KindSettings, ID: "settings-transfer", Label: i18n.T(ctx, "Settings transfer"), URL: PagePath},
			Changes: []audit.Change{
				{Field: i18n.T(ctx, "File"), To: st.FileName},
				{Field: i18n.T(ctx, "Sections"), To: strings.Join(sections, ", ")},
				{Field: i18n.T(ctx, "Applied"), To: strconv.Itoa(st.Applied)},
			},
		})
		r.cfg.Logger.Info("settings applied", "applied", st.Applied, "refused", st.RefusedCount)
	case errors.Is(err, transfer.ErrChanged):
		// Not a failure: the person looks at the new comparison.
		st.Stage, st.Error = StageUploaded, i18n.ErrorText(ctx, err)
	case ctx.Err() != nil:
		st.Stage = StageStopped
		r.cfg.Logger.Info("applying settings stopped with the site")
	default:
		st.Stage = StageFailed
		if i18n.IsUserError(err) {
			st.Error = i18n.ErrorText(ctx, err)
		} else {
			st.Detail = err.Error()
		}
		r.cfg.Logger.Error("applying settings failed, nothing is changed", "error", err)
	}
	if st.Stage != StageDone && before != "" {
		// Nothing is changed: there is nothing to go back to.
		_ = os.Remove(r.path(before))
	}
	if err := r.save(st); err != nil {
		r.cfg.Logger.Error("saving the state of the settings transfer", "error", err)
	}
	r.active = nil
	r.purgeBefore()
}

// Before opens the file with the settings as they were before the last run;
// ErrNoFile - there is none.
func (r *Runs) Before() (io.ReadSeekCloser, string, error) {
	st, err := r.State()
	if err != nil {
		return nil, "", err
	}
	if st.Before == "" {
		return nil, "", ErrNoFile
	}
	f, err := os.Open(r.path(filepath.Base(st.Before)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", ErrNoFile
	}
	return f, "settings-" + st.Before, err
}

// Reset forgets the uploaded file and what came of it. The settings as they
// were stay on the server.
func (r *Runs) Reset() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil {
		return ErrRunning
	}
	return errors.Join(remove(r.path(fileName)), remove(r.path(stateName)))
}

// remove deletes a file that may be gone already.
func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// purgeBefore leaves the latest keepBefore files with the settings as they
// were; r.mu is held.
func (r *Runs) purgeBefore() {
	// By the time in their names: in order.
	files, _ := filepath.Glob(r.path(beforePrefix + "*.yaml"))
	for i := 0; i < len(files)-keepBefore; i++ {
		if err := remove(files[i]); err != nil {
			r.cfg.Logger.Error("deleting an old file of settings", "error", err)
		}
	}
}

// PurgeJob - the job deleting the uploaded file kept longer than KeepFile.
func (r *Runs) PurgeJob() service.Job {
	return service.Job{Name: "settings-transfer", Every: time.Hour, Run: func(context.Context) error { return r.purge() }}
}

func (r *Runs) purge() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, err := r.state()
	if err != nil || !st.HasFile || r.active != nil || r.cfg.Now().Sub(st.Uploaded) < KeepFile {
		return err
	}
	if err := remove(r.path(fileName)); err != nil {
		return err
	}
	if st.Stage == StageUploaded {
		// Nothing came of it.
		return remove(r.path(stateName))
	}
	return nil
}
