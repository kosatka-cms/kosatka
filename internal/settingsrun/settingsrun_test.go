package settingsrun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

const testFile = "format: kosatka-settings\nversion: 1\nengine: v1.2.3\nsections: [date_formats, roles]\ndate_formats:\n  - {name: short, label: Short, pattern: Y-m-d}\nroles:\n  - {name: editor, label: Editors}\n"

// testRuns - Runs in a directory of the test's, with a clock to move; its
// site has no database: what is applied fails.
func testRuns(t *testing.T) (r *Runs, now *time.Time) {
	t.Helper()
	at := time.Date(2027, 2, 3, 4, 5, 6, 0, time.UTC)
	now = &at
	ctx, stop := context.WithCancel(context.Background())
	r = New(ctx, Config{
		Dir: filepath.Join(t.TempDir(), "transfer"), Logger: slog.New(slog.DiscardHandler),
		Site:    func() *transfer.Site { panic("no database") },
		Refresh: func(context.Context, []string) error { return nil },
		Now:     func() time.Time { return *now },
	})
	t.Cleanup(func() {
		stop()
		<-r.Done()
	})
	return r, now
}

func state(t *testing.T, r *Runs) State {
	t.Helper()
	st, err := r.State()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// TestUpload - an uploaded file is told with what it is; one that isn't a
// file of settings is refused, with each mistake, and the one before stays;
// deleted - nothing is left.
func TestUpload(t *testing.T) {
	r, now := testRuns(t)
	if st := state(t, r); st.Stage != "" || st.HasFile {
		t.Errorf("before any file: %+v", st)
	}
	if err := r.Upload(`C:\files\my site.yaml`, strings.NewReader(testFile)); err != nil {
		t.Fatal(err)
	}
	st := state(t, r)
	if st.Stage != StageUploaded || !st.HasFile || st.FileName != "my site.yaml" || st.FileSize != len(testFile) || st.Engine != "v1.2.3" ||
		!st.Uploaded.Equal(*now) || !st.Has(transfer.SectionRoles) || st.Has(transfer.SectionMenus) || st.ID == "" {
		t.Errorf("uploaded: %+v", st)
	}
	for name, c := range map[string]struct {
		file io.Reader
		want string
	}{
		"empty":             {strings.NewReader(""), ErrNoFile.Error()},
		"something else":    {strings.NewReader("<html></html>"), "not a file of a Kosatka site's settings"},
		"too large":         {io.MultiReader(strings.NewReader(testFile), bytes.NewReader(bytes.Repeat([]byte("#"), transfer.MaxSize))), "MB"},
		"an upload cut off": {io.MultiReader(strings.NewReader(testFile), broken{}), "interrupted"},
	} {
		err := r.Upload("other.yaml", c.file)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(c.want)) || !i18n.IsUserError(err) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if got := state(t, r); got.ID != st.ID {
		t.Errorf("after the files refused: %+v", got)
	}
	if err := r.Upload("again.yaml", strings.NewReader(testFile)); err != nil {
		t.Fatal(err)
	}
	if got := state(t, r); got.ID == st.ID {
		t.Error("another upload has the ID of the first")
	}
	if err := r.Reset(); err != nil {
		t.Fatal(err)
	}
	if st := state(t, r); st.Stage != "" || st.HasFile {
		t.Errorf("after deleting: %+v", st)
	}
	if err := r.Reset(); err != nil {
		t.Errorf("deleting nothing: %v", err)
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// TestStart - a page of another file, one with nothing chosen and one with
// no file apply nothing; an error is kept for the page, and the file to try
// again.
func TestStart(t *testing.T) {
	r, _ := testRuns(t)
	start := func(id string, sections ...string) error {
		return r.Start(context.Background(), StartConfig{ID: id, Sections: sections, UserID: 1, Lang: "en"})
	}
	if err := start("", transfer.SectionRoles); !errors.Is(err, ErrNoFile) {
		t.Errorf("no file: %v", err)
	}
	if err := r.Upload("site.yaml", strings.NewReader(testFile)); err != nil {
		t.Fatal(err)
	}
	id := state(t, r).ID
	if err := start("another", transfer.SectionRoles); !errors.Is(err, ErrOther) {
		t.Errorf("another file: %v", err)
	}
	if err := start(id); !errors.Is(err, ErrNothing) {
		t.Errorf("nothing chosen: %v", err)
	}
	if err := start(id, transfer.SectionDateFormats); err != nil {
		t.Fatal(err)
	}
	r.wg.Wait()
	st := state(t, r)
	if st.Stage != StageFailed || !strings.Contains(st.Detail, "no database") || !st.HasFile || st.Before != "" || st.Last().IsZero() {
		t.Errorf("failed: %+v", st)
	}
	if _, _, err := r.Before(); !errors.Is(err, ErrNoFile) {
		t.Errorf("the settings as they were, nothing applied: %v", err)
	}
}

// TestStoppedWithTheSite - the process ended while the settings were being
// applied: the next one tells so.
func TestStoppedWithTheSite(t *testing.T) {
	r, now := testRuns(t)
	if err := r.Upload("site.yaml", strings.NewReader(testFile)); err != nil {
		t.Fatal(err)
	}
	st := state(t, r)
	st.Stage, st.Started = StageRunning, *now
	if err := r.save(st); err != nil {
		t.Fatal(err)
	}
	if st := state(t, r); st.Stage != StageStopped || !st.HasFile || !st.Last().Equal(*now) {
		t.Errorf("%+v", st)
	}
}

// TestPurge - the uploaded file isn't kept for long; what came of it stays.
// Of the settings as they were the latest are kept.
func TestPurge(t *testing.T) {
	r, now := testRuns(t)
	upload := func() {
		t.Helper()
		if err := r.Upload("site.yaml", strings.NewReader(testFile)); err != nil {
			t.Fatal(err)
		}
	}
	purge := func() State {
		t.Helper()
		if err := r.PurgeJob().Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		return state(t, r)
	}
	purge()
	upload()
	if st := purge(); !st.HasFile {
		t.Error("a new file is deleted")
	}
	*now = now.Add(KeepFile)
	if st := purge(); st.HasFile || st.Stage != "" {
		t.Errorf("an old file never applied: %+v", st)
	}
	upload()
	st := state(t, r)
	st.Stage, st.Applied = StageDone, 5
	if err := r.save(st); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(KeepFile)
	if st := purge(); st.HasFile || st.Applied != 5 {
		t.Errorf("an old file applied: %+v", st)
	}

	for i := range keepBefore + 2 {
		name := beforePrefix + now.Add(time.Duration(i)*time.Second).Format("20060102-150405") + ".yaml"
		if err := os.WriteFile(r.path(name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.purgeBefore()
	left, _ := filepath.Glob(r.path(beforePrefix + "*"))
	if len(left) != keepBefore || !strings.HasSuffix(left[0], now.Add(2*time.Second).Format("150405")+".yaml") {
		t.Errorf("left: %q", left)
	}
}
