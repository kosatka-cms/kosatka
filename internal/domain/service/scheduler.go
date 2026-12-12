package service

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/audit"
	"github.com/kosatka-cms/kosatka/pkg/panicsafe"
)

// Job - a task the Scheduler runs in the background every Every (a
// minute at least). Module - the module whose job it is: it runs only
// while the module is enabled; empty - the core's.
type Job struct {
	Name   string
	Module string
	Every  time.Duration
	Run    func(ctx context.Context) error
}

// registeredJobs - the jobs added before the scheduler is built (the
// modules', from their Wire).
var (
	registeredJobsMu sync.Mutex
	registeredJobs   []Job
)

// RegisterJob adds a job every Scheduler started afterwards runs; a job
// of the same name is replaced (the app built again in one process - the
// tests - wires the modules again).
func RegisterJob(j Job) {
	registeredJobsMu.Lock()
	defer registeredJobsMu.Unlock()
	if i := slices.IndexFunc(registeredJobs, func(r Job) bool { return r.Name == j.Name }); i >= 0 {
		registeredJobs[i] = j
		return
	}
	registeredJobs = append(registeredJobs, j)
}

// SchedulerTick - how often the scheduler looks for due jobs.
const SchedulerTick = time.Minute

// jobTimeout - how long one run of a job may take.
const jobTimeout = 50 * time.Second

// Scheduler - the site's background jobs: one loop in the site's own
// process, a tick a minute, each due job run in turn. No cron on the
// server: the site's service runs them while it runs.
type Scheduler struct {
	logger *slog.Logger
	now    func() time.Time

	mu   sync.Mutex
	jobs []Job
	last map[string]time.Time
	tick time.Time
	// done - closed when the loop Start began has returned.
	done chan struct{}
	// paused - no job runs while it says so (the database gone, SetPaused).
	paused func() bool
	// soon - the jobs asked to run at once (RunSoon), by name.
	soon chan string
}

// running - the scheduler whose loop runs (Start): RunJobSoon's. The app
// serves one site, one scheduler, at a time.
var running atomic.Pointer[Scheduler]

// RunJobSoon asks the running scheduler to run the job name at once - after
// the one running, if any - not waiting for its time; its schedule stays.
// A job of a disabled module, or while the jobs are paused, doesn't run;
// no scheduler running - nothing (the job runs at its time).
func RunJobSoon(name string) {
	if s := running.Load(); s != nil {
		s.RunSoon(name)
	}
}

// RunSoon - see RunJobSoon. A job asked for again before it ran runs once.
func (s *Scheduler) RunSoon(name string) {
	select {
	case s.soon <- name:
	default: // the queue full: those asked run first, this one at its time
	}
}

// SetPaused - no job runs while paused says so (the database doesn't
// answer: each run would only fail and log it); the jobs due run on the
// first tick after.
func (s *Scheduler) SetPaused(paused func() bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = paused
}

// NewScheduler - a scheduler with no jobs yet, logging to logger.
func NewScheduler(logger *slog.Logger) *Scheduler {
	return &Scheduler{logger: logger.With("component", "scheduler"), now: time.Now, last: map[string]time.Time{}, done: make(chan struct{}), soon: make(chan string, 16)}
}

// Add adds a job of the core's.
func (s *Scheduler) Add(j Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, j)
}

// Start runs the due jobs now and then every tick, with the registered
// ones (RegisterJob), until ctx ends.
func (s *Scheduler) Start(ctx context.Context) {
	registeredJobsMu.Lock()
	s.mu.Lock()
	s.jobs = append(s.jobs, registeredJobs...)
	s.mu.Unlock()
	registeredJobsMu.Unlock()
	running.Store(s)
	go func() {
		defer close(s.done)
		defer running.CompareAndSwap(s, nil)
		defer panicsafe.Recover(s.logger, "scheduler")
		ticker := time.NewTicker(SchedulerTick)
		defer ticker.Stop()
		s.Tick(ctx)
		for {
			select {
			case <-ticker.C:
				s.Tick(ctx)
			case name := <-s.soon:
				s.runSoon(ctx, name)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// runSoon runs the job name asked for (RunSoon) - once, however many
// times it was asked meanwhile - unless its module is disabled or the
// jobs are paused.
func (s *Scheduler) runSoon(ctx context.Context, name string) {
	others := map[string]bool{}
drain:
	for {
		select {
		case other := <-s.soon:
			if other != name {
				others[other] = true
			}
		default:
			break drain
		}
	}
	defer func() {
		for other := range others {
			s.RunSoon(other)
		}
	}()
	s.mu.Lock()
	i := slices.IndexFunc(s.jobs, func(j Job) bool { return j.Name == name })
	var j Job
	if i >= 0 {
		j = s.jobs[i]
	}
	paused := s.paused
	s.mu.Unlock()
	if i < 0 || (j.Module != "" && !ModuleEnabled(j.Module)) || (paused != nil && paused()) {
		return
	}
	s.run(ctx, j)
}

// Done - closed once the loop has returned (Start's ctx ended), its
// running job finished.
func (s *Scheduler) Done() <-chan struct{} { return s.done }

// Tick runs the jobs that are due: never run, or last run at least their
// Every ago (a few seconds' slack, so a minute's job runs every tick).
func (s *Scheduler) Tick(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	jobs := append([]Job(nil), s.jobs...)
	paused := s.paused
	s.mu.Unlock()
	if paused != nil && paused() {
		jobs = nil
	}
	for _, j := range jobs {
		if j.Module != "" && !ModuleEnabled(j.Module) {
			continue
		}
		s.mu.Lock()
		last := s.last[j.Name]
		s.mu.Unlock()
		if !last.IsZero() && now.Sub(last) < max(j.Every, SchedulerTick)-5*time.Second {
			continue
		}
		s.run(ctx, j)
		s.mu.Lock()
		s.last[j.Name] = now
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.tick = now
	s.mu.Unlock()
}

// run runs one job; its error or panic is logged here (no caller to
// return it to), the other jobs go on. The actions it records are the
// site's own (audit.Actor.System).
func (s *Scheduler) run(ctx context.Context, j Job) {
	defer panicsafe.Recover(s.logger, "job "+j.Name)
	ctx, cancel := context.WithTimeout(audit.WithActor(ctx, audit.Actor{System: true}), jobTimeout)
	defer cancel()
	if err := j.Run(ctx); err != nil {
		s.logger.Error("background job failed", "job", j.Name, "error", err)
	}
}

// LastTick - when the scheduler last looked for due jobs; zero - not yet.
func (s *Scheduler) LastTick() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tick
}
