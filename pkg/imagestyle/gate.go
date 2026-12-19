package imagestyle

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrBusy - the derivative isn't made: as many are being made as the
// server makes at once, and none finished in time. Ask again later.
var ErrBusy = errors.New("too many images being rendered at once")

// renderWait - how long a request for a missing derivative waits for its
// turn before ErrBusy: less than a server's usual write timeout, so the
// visitor gets an answer.
const renderWait = 10 * time.Second

// renderGate limits how many derivatives are made at once - everything
// it takes, the lookups in the database included: a page of new images
// asks for each of them at once, and a request waiting for its turn
// holds nothing.
type renderGate chan struct{}

func newRenderGate(n int) renderGate { return make(renderGate, n) }

// enter takes a turn, waiting at most wait (0 - as long as ctx lasts);
// the returned func gives it back. ErrBusy when wait passes.
func (g renderGate) enter(ctx context.Context, wait time.Duration) (func(), error) {
	leave := func() { <-g }
	select {
	case g <- struct{}{}:
		return leave, nil
	default:
	}
	var timeout <-chan time.Time
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		timeout = t.C
	}
	select {
	case g <- struct{}{}:
		return leave, nil
	case <-timeout:
		return nil, ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// gated - a processor whose services share its renderGate
// (ImagingProcessor).
type gated interface {
	renderGate() renderGate
}

// gateOf - the gate the services rendering with p share: p's own, or a
// new one for a processor that has none.
func gateOf(p ImageProcessor) renderGate {
	if g, ok := p.(gated); ok {
		return g.renderGate()
	}
	return newRenderGate(renderSlots)
}

// flights makes each derivative once when it is asked for many times at
// once: the first request makes it, the others wait for that. A key is
// forgotten as soon as its derivative is made. The zero value is ready
// to use.
type flights struct {
	mu sync.Mutex
	m  map[string]*flight
}

type flight struct {
	done chan struct{}
	err  error
}

// do runs run once for all the callers of key at the moment, and waits
// for it as long as ctx lasts; run goes on when the callers leave, so
// the derivative is still made for the next one.
func (f *flights) do(ctx context.Context, key string, run func() error) error {
	f.mu.Lock()
	c, ok := f.m[key]
	if !ok {
		if f.m == nil {
			f.m = map[string]*flight{}
		}
		c = &flight{done: make(chan struct{})}
		f.m[key] = c
		go func() {
			c.err = run()
			f.mu.Lock()
			delete(f.m, key)
			f.mu.Unlock()
			close(c.done)
		}()
	}
	f.mu.Unlock()
	select {
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
