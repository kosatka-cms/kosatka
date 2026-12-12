package importrun

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// testSource - a source with a page: a text file, a content type, a
// switch; its run is what run does with the flags and the arguments.
func testSource(run func(ctx context.Context, typ string, drafts bool, args []string) error) importkit.Source {
	return importkit.Source{
		Name: "notes", Module: "notes_import",
		New: func(fs *flag.FlagSet) importkit.Runner {
			typ := fs.String("type", "article", "")
			drafts := fs.Bool("drafts", false, "")
			return func(ctx context.Context, _ importkit.Import, args []string) error {
				if run == nil {
					return nil
				}
				return run(ctx, *typ, *drafts, args)
			}
		},
		Page: &importkit.Page{
			Title: "Import notes", File: &importkit.FileInput{Label: "File", Extensions: []string{".txt"}},
			Options: []importkit.Option{
				{Flag: "type", Label: "Type", Kind: importkit.OptionContentType},
				{Flag: "drafts", Label: "Drafts", Kind: importkit.OptionSwitch},
			},
		},
	}
}

// testRuns - Runs in a directory of the test's, their jobs run with no
// Import; mod changes the config.
func testRuns(t *testing.T, mod func(*Config)) *Runs {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	cfg := Config{
		Dir:    filepath.Join(t.TempDir(), "import"),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Check:  func(context.Context, importkit.Source) error { return nil },
		Run: func(ctx context.Context, job Job) (bool, error) {
			_, _ = fmt.Fprintf(job.Out, "dry run: %v\n", job.DryRun)
			return !job.DryRun, job.Run(ctx, nil, job.Args)
		},
	}
	if mod != nil {
		mod(&cfg)
	}
	r := New(ctx, cfg)
	t.Cleanup(func() {
		stop()
		<-r.Done()
	})
	return r
}

// waitRun waits for src's run to end: its state.
func waitRun(t *testing.T, r *Runs, src importkit.Source) State {
	t.Helper()
	for range 500 {
		st, err := r.State(src)
		if err != nil {
			t.Fatal(err)
		}
		if st.Stage != StageRunning {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the run didn't end")
	return State{}
}

// TestUpload - a file in parts: a part sent again is taken, one out of
// order or of another upload isn't; names and sizes the page doesn't take
// are refused; the whole file is kept under a name of its own, the next
// one replaces it.
func TestUpload(t *testing.T) {
	src := testSource(nil)
	r := testRuns(t, nil)
	for _, c := range []struct {
		name string
		size int64
		want error
	}{
		{"", 5, ErrNoFile}, {"a.txt", 0, ErrNoFile}, {"a.exe", 5, ErrFileType}, {"a.txt", MaxUpload + 1, ErrTooBig},
	} {
		if _, err := r.Begin(src, c.name, c.size); !errors.Is(err, c.want) {
			t.Errorf("Begin(%q, %d) = %v, want %v", c.name, c.size, err, c.want)
		}
	}

	id, err := r.Begin(src, `C:\Users\Ivy\My notes.TXT`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.Append(src, id, 0, []byte("01234")); err != nil || n != 5 {
		t.Fatalf("the first part: %d, %v", n, err)
	}
	if _, err := r.Append(src, id, 7, []byte("789")); !errors.Is(err, ErrUpload) {
		t.Errorf("a part after a gap: %v", err)
	}
	if _, err := r.Append(src, "another", 5, []byte("56789")); !errors.Is(err, ErrUpload) {
		t.Errorf("a part of another upload: %v", err)
	}
	if _, err := r.Append(src, id, 5, []byte("56789 and more")); !errors.Is(err, ErrUpload) {
		t.Errorf("more than the file has: %v", err)
	}
	// The answer to the first part was lost: it comes again.
	if n, err := r.Append(src, id, 0, []byte("01234")); err != nil || n != 5 {
		t.Fatalf("the first part again: %d, %v", n, err)
	}
	if st, _ := r.State(src); st.HasFile {
		t.Error("the file is there before its last part")
	}
	if n, err := r.Append(src, id, 5, []byte("56789")); err != nil || n != 10 {
		t.Fatalf("the last part: %d, %v", n, err)
	}
	st, err := r.State(src)
	if err != nil || st.Stage != StageUploaded || !st.HasFile || st.FileName != "My notes.TXT" || st.FileSize != 10 {
		t.Fatalf("the state: %+v, %v", st, err)
	}
	path := filepath.Join(r.cfg.Dir, "notes", "file.txt")
	if data, err := os.ReadFile(path); err != nil || string(data) != "0123456789" {
		t.Errorf("the file: %q, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v, %v", info.Mode(), err)
	}

	if err := r.Upload(src, "next.txt", 4, strings.NewReader("next")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "next" {
		t.Errorf("the next file: %q", data)
	}
	if err := r.Upload(src, "cut.txt", 9, strings.NewReader("short")); !errors.Is(err, ErrUpload) {
		t.Errorf("a file shorter than it said: %v", err)
	}
	if err := r.Reset(src); err != nil {
		t.Fatal(err)
	}
	if st, err := r.State(src); err != nil || st.Stage != "" || st.HasFile {
		t.Errorf("after a reset: %+v, %v", st, err)
	}
}

// TestImportAfterCheck - no run without a file, no import without a
// check; the check keeps the file, the import has the check's options,
// refreshes the site and deletes the file; its report stays.
func TestImportAfterCheck(t *testing.T) {
	ctx := context.Background()
	var ran []string
	src := testSource(func(_ context.Context, typ string, drafts bool, args []string) error {
		data, err := os.ReadFile(args[0])
		ran = append(ran, fmt.Sprintf("%s %v %s", typ, drafts, data))
		return err
	})
	refreshed := 0
	r := testRuns(t, func(c *Config) { c.Refresh = func(context.Context) error { refreshed++; return nil } })

	if err := r.Start(ctx, src, StartConfig{DryRun: true}); !errors.Is(err, ErrNoFile) {
		t.Errorf("a check without a file: %v", err)
	}
	if err := r.Upload(src, "a.txt", 2, strings.NewReader("hi")); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, src, StartConfig{}); !errors.Is(err, ErrUnready) {
		t.Errorf("an import without a check: %v", err)
	}
	form := map[string]string{"type": " page ", "drafts": "1", "uploads": "/etc"}
	if err := r.Start(ctx, src, StartConfig{DryRun: true, Options: FormOptions(src, func(name string) string { return form[name] })}); err != nil {
		t.Fatal(err)
	}
	st := waitRun(t, r, src)
	if !st.Checked() || !st.HasFile || st.Report != "dry run: true\n" || refreshed != 0 || st.Ended.IsZero() {
		t.Fatalf("after the check: %+v, refreshed %d", st, refreshed)
	}
	if opts := Options(src, st); len(opts) != 2 || opts[0].Value != "page" || opts[0].Default != "article" || opts[1].Value != "true" {
		t.Errorf("the options after the check: %+v", opts)
	}
	if err := r.Start(ctx, src, StartConfig{}); err != nil {
		t.Fatal(err)
	}
	st = waitRun(t, r, src)
	if st.Stage != StageDone || st.DryRun || st.HasFile || st.Report != "dry run: false\n" || refreshed != 1 {
		t.Fatalf("after the import: %+v, refreshed %d", st, refreshed)
	}
	if _, err := os.Stat(filepath.Join(r.cfg.Dir, "notes", "file.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the imported file: %v, want deleted", err)
	}
	if want := []string{"page true hi", "page true hi"}; strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Errorf("the runs: %q, want %q", ran, want)
	}
	if err := r.Start(ctx, src, StartConfig{}); !errors.Is(err, ErrNoFile) {
		t.Errorf("the import again without a file: %v", err)
	}
}

// TestRunFails - why a run failed: a message for the person, or the error
// itself; a panic is a failure too. The import may go on afterwards.
func TestRunFails(t *testing.T) {
	ctx := context.Background()
	var fail func() error
	src := testSource(func(context.Context, string, bool, []string) error { return fail() })
	var log bytes.Buffer
	r := testRuns(t, func(c *Config) { c.Logger = slog.New(slog.NewTextHandler(&log, nil)) })
	if err := r.Upload(src, "a.txt", 2, strings.NewReader("hi")); err != nil {
		t.Fatal(err)
	}
	run := func(dryRun bool) State {
		t.Helper()
		if err := r.Start(ctx, src, StartConfig{DryRun: dryRun}); err != nil {
			t.Fatal(err)
		}
		return waitRun(t, r, src)
	}
	fail = func() error { return fmt.Errorf("%w: at line 3", i18n.Errorf("The file isn't notes.")) }
	if st := run(true); st.Stage != StageFailed || st.Error != "The file isn't notes." || st.Detail != "" || st.Unfinished() {
		t.Errorf("a file of another kind: %+v", st)
	}
	fail = func() error { return nil }
	run(true)
	fail = func() error { return errors.New("disk full") }
	if st := run(false); st.Stage != StageFailed || st.Error != "" || st.Detail != "disk full" || !st.Unfinished() || !st.HasFile {
		t.Errorf("the import failed: %+v", st)
	}
	fail = func() error { panic("oops") }
	if st := run(false); st.Stage != StageFailed || st.Detail != "panic: oops" || st.Report != "dry run: false\n" {
		t.Errorf("a panic: %+v", st)
	}
	fail = func() error { return nil }
	if st := run(false); st.Stage != StageDone || st.HasFile {
		t.Errorf("the import gone on with: %+v", st)
	}
	if !strings.Contains(log.String(), "disk full") {
		t.Errorf("the log has no failure:\n%s", log.String())
	}
}

// TestRunStops - one run at a time on the site; a run shows its progress,
// is stopped by a person and with the site, after which none starts.
func TestRunStops(t *testing.T) {
	ctx := context.Background()
	started := make(chan struct{})
	src := testSource(func(ctx context.Context, _ string, _ bool, _ []string) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	other := testSource(nil)
	other.Name = "letters"
	siteCtx, stopSite := context.WithCancel(ctx)
	defer stopSite()
	r := testRuns(t, nil)
	r2 := New(siteCtx, r.cfg)
	for _, s := range []importkit.Source{src, other} {
		if err := r2.Upload(s, "a.txt", 2, strings.NewReader("hi")); err != nil {
			t.Fatal(err)
		}
	}
	r2.cfg.Run = func(ctx context.Context, job Job) (bool, error) {
		job.OnProgress("notes: 1 of 2")
		return false, job.Run(ctx, nil, job.Args)
	}
	if err := r2.Start(ctx, src, StartConfig{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	<-started
	if st, _ := r2.State(src); st.Stage != StageRunning || st.Progress != "notes: 1 of 2" {
		t.Errorf("the run under way: %+v", st)
	}
	if err := r2.Start(ctx, other, StartConfig{DryRun: true}); !errors.Is(err, ErrRunning) {
		t.Errorf("another import meanwhile: %v", err)
	}
	if _, err := r2.Begin(src, "b.txt", 3); !errors.Is(err, ErrRunning) {
		t.Errorf("another file meanwhile: %v", err)
	}
	if err := r2.Reset(src); !errors.Is(err, ErrRunning) {
		t.Errorf("a reset meanwhile: %v", err)
	}
	// Another process reading the state: the run isn't its own.
	if st, _ := r.State(src); st.Stage != StageStopped {
		t.Errorf("a run cut by a restart: %+v", st)
	}
	r2.Stop(src)
	if st := waitRun(t, r2, src); st.Stage != StageStopped || !st.HasFile {
		t.Errorf("stopped: %+v", st)
	}
	if err := r2.Start(ctx, src, StartConfig{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	<-started
	stopSite()
	<-r2.Done()
	if st, _ := r2.State(src); st.Stage != StageStopped {
		t.Errorf("the site stopped: %+v", st)
	}
	if err := r2.Start(ctx, src, StartConfig{DryRun: true}); !errors.Is(err, ErrRunning) {
		t.Errorf("a run after the site stopped: %v", err)
	}
}

// TestPurge - a file nobody imported goes after KeepUploads with its
// check's report; an import's report stays.
func TestPurge(t *testing.T) {
	ctx := context.Background()
	src, done := testSource(nil), testSource(nil)
	done.Name = "letters"
	now := time.Now()
	r := testRuns(t, func(c *Config) { c.Now = func() time.Time { return now } })
	for _, s := range []importkit.Source{src, done} {
		if err := r.Upload(s, "a.txt", 2, strings.NewReader("hi")); err != nil {
			t.Fatal(err)
		}
		if err := r.Start(ctx, s, StartConfig{DryRun: true}); err != nil {
			t.Fatal(err)
		}
		waitRun(t, r, s)
	}
	if err := r.Start(ctx, done, StartConfig{}); err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, done)
	if err := r.purge(); err != nil {
		t.Fatal(err)
	}
	if st, _ := r.State(src); !st.HasFile {
		t.Error("a fresh file purged")
	}
	now = now.Add(KeepUploads + time.Hour)
	if err := r.purge(); err != nil {
		t.Fatal(err)
	}
	if st, _ := r.State(src); st.HasFile || st.Stage != "" {
		t.Errorf("the old file: %+v", st)
	}
	if st, _ := r.State(done); st.Stage != StageDone || st.Report == "" {
		t.Errorf("the import's report: %+v", st)
	}
}
