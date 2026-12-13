package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/audit"
)

// TestSchedulerTick - a job runs on the first tick and again once its
// Every has passed; a failing or panicking job doesn't stop the others; a
// disabled module's job doesn't run.
func TestSchedulerTick(t *testing.T) {
	now := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	s := NewScheduler(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return now }
	runs := map[string]int{}
	job := func(name string, every time.Duration, err error) Job {
		return Job{Name: name, Every: every, Run: func(context.Context) error {
			runs[name]++
			if name == "panics" {
				panic("boom")
			}
			return err
		}}
	}
	s.Add(job("minute", time.Minute, nil))
	s.Add(job("hourly", time.Hour, nil))
	s.Add(job("fails", time.Minute, errors.New("down")))
	s.Add(job("panics", time.Minute, nil))
	SetModules(map[string]bool{"scheduler-test-module": false})
	t.Cleanup(func() { SetModules(map[string]bool{"scheduler-test-module": true}) })
	off := job("module", time.Minute, nil)
	off.Module = "scheduler-test-module"
	s.Add(off)

	s.Tick(context.Background())
	now = now.Add(time.Minute)
	s.Tick(context.Background())
	want := map[string]int{"minute": 2, "hourly": 1, "fails": 2, "panics": 2}
	for name, n := range want {
		if runs[name] != n {
			t.Errorf("%s ran %d times, want %d", name, runs[name], n)
		}
	}
	if runs["module"] != 0 {
		t.Error("a disabled module's job ran")
	}
	if !s.LastTick().Equal(now) {
		t.Errorf("last tick %v, want %v", s.LastTick(), now)
	}
}

// TestSchedulerActor - what a job records for the action log is the
// site's own action.
func TestSchedulerActor(t *testing.T) {
	got := captureActions(t)
	s := NewScheduler(slog.New(slog.DiscardHandler))
	s.Add(Job{Name: "records", Every: time.Minute, Run: func(ctx context.Context) error {
		audit.Record(ctx, audit.Action{Type: audit.NodeDelete})
		return nil
	}})
	s.Tick(context.Background())
	if len(*got) != 1 || (*got)[0].Actor != (audit.Actor{System: true}) {
		t.Errorf("recorded: %+v", *got)
	}
}

// TestSchedulerPaused - no job runs while the scheduler is paused (the
// database gone); the due ones run on the first tick after.
func TestSchedulerPaused(t *testing.T) {
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	s := NewScheduler(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return now }
	runs := 0
	s.Add(Job{Name: "hourly", Every: time.Hour, Run: func(context.Context) error { runs++; return nil }})
	down := true
	s.SetPaused(func() bool { return down })
	s.Tick(context.Background())
	now = now.Add(time.Minute)
	s.Tick(context.Background())
	if runs != 0 {
		t.Fatalf("ran %d times while paused", runs)
	}
	down = false
	now = now.Add(time.Minute)
	s.Tick(context.Background())
	if runs != 1 {
		t.Errorf("ran %d times after the pause, want 1", runs)
	}
	if !s.LastTick().Equal(now) {
		t.Errorf("last tick %v, want %v", s.LastTick(), now)
	}
}

// TestRegisterJobReplaces - a job registered again under its name (the
// app wired again in one process) replaces the earlier one.
func TestRegisterJobReplaces(t *testing.T) {
	registeredJobsMu.Lock()
	saved := registeredJobs
	registeredJobs = nil
	registeredJobsMu.Unlock()
	t.Cleanup(func() {
		registeredJobsMu.Lock()
		registeredJobs = saved
		registeredJobsMu.Unlock()
	})
	var ran []string
	for _, site := range []string{"first", "second"} {
		RegisterJob(Job{Name: "mail", Every: time.Minute, Run: func(context.Context) error { ran = append(ran, site); return nil }})
	}
	RegisterJob(Job{Name: "cleanup", Every: time.Hour, Run: func(context.Context) error { return nil }})
	if len(registeredJobs) != 2 {
		t.Fatalf("%d jobs registered, want mail and cleanup", len(registeredJobs))
	}
	_ = registeredJobs[0].Run(context.Background())
	if len(ran) != 1 || ran[0] != "second" {
		t.Errorf("the mail job registered is %v, want the second", ran)
	}
}

// TestRunJobSoon - a job asked for runs at once, not waiting for its
// time, once however often it was asked meanwhile; another one asked
// meanwhile runs after it; a disabled module's job, an unknown one, or
// any while paused doesn't; with no scheduler running, asking does
// nothing.
func TestRunJobSoon(t *testing.T) {
	RunJobSoon("nothing runs") // no scheduler: no panic, nothing
	s := NewScheduler(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ran := make(chan string, 16)
	job := func(name string) Job {
		return Job{Name: name, Every: time.Hour, Run: func(context.Context) error {
			ran <- name
			return nil
		}}
	}
	s.Add(job("send"))
	s.Add(job("other"))
	// busy runs until it is told to end: what is asked meanwhile waits.
	started, end := make(chan struct{}), make(chan struct{})
	s.Add(Job{Name: "busy", Every: time.Hour, Run: func(context.Context) error {
		started <- struct{}{}
		<-end
		return nil
	}})
	SetModules(map[string]bool{"scheduler-soon-module": false})
	t.Cleanup(func() { SetModules(map[string]bool{"scheduler-soon-module": true}) })
	off := job("module")
	off.Module = "scheduler-soon-module"
	s.Add(off)
	var down atomic.Bool
	s.SetPaused(down.Load)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); <-s.Done() })
	// The first tick runs every job.
	s.Start(ctx)
	first := map[string]bool{}
	for range 2 {
		first[<-ran] = true
	}
	<-started
	end <- struct{}{}
	if !first["send"] || !first["other"] {
		t.Fatalf("the first tick ran %v", first)
	}

	next := func() string {
		t.Helper()
		select {
		case name := <-ran:
			return name
		case <-time.After(5 * time.Second):
			return ""
		}
	}
	none := func(what string) {
		t.Helper()
		select {
		case name := <-ran:
			t.Errorf("%s: %s ran", what, name)
		case <-time.After(200 * time.Millisecond):
		}
	}
	RunJobSoon("send")
	if got := next(); got != "send" {
		t.Fatalf("asked for send: ran %q", got)
	}
	none("send asked once")

	RunJobSoon("module")
	RunJobSoon("unknown")
	none("a disabled module's job, an unknown one")

	down.Store(true)
	RunJobSoon("send")
	none("paused")
	down.Store(false)

	s.RunSoon("busy")
	<-started
	s.RunSoon("send")
	s.RunSoon("other")
	s.RunSoon("send")
	end <- struct{}{}
	got := map[string]int{}
	got[next()]++
	got[next()]++
	none("asked twice")
	if got["send"] != 1 || got["other"] != 1 {
		t.Errorf("ran %v, want send and other once each", got)
	}
}
