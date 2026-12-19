package imagestyle

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	"github.com/kosatka-cms/kosatka/pkg/filestore"
)

// TestRenderGate - a turn when one is free; none in wait - ErrBusy; the
// caller gone - its context's error; a turn given back is taken again.
func TestRenderGate(t *testing.T) {
	g := newRenderGate(1)
	leave, err := g.enter(context.Background(), time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.enter(context.Background(), 20*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Errorf("no turn free: %v, want ErrBusy", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.enter(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("caller gone: %v", err)
	}
	leave()
	if leave, err := g.enter(context.Background(), time.Millisecond); err != nil {
		t.Errorf("after leave: %v", err)
	} else {
		leave()
	}
}

// TestFlights - the callers of a key at the moment share one run; the
// next one after it runs again; a caller that leaves doesn't stop it.
func TestFlights(t *testing.T) {
	var f flights
	var runs atomic.Int32
	release := make(chan struct{})
	run := func() error {
		runs.Add(1)
		<-release
		return nil
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := f.do(context.Background(), "k", run); err != nil {
				t.Error(err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for runs.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if err := f.do(ctx, "k", run); !errors.Is(err, context.Canceled) {
		t.Errorf("a caller gone: %v", err)
	}
	close(release)
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Errorf("runs = %d, want 1", n)
	}
	if err := f.do(context.Background(), "k", run); err != nil || runs.Load() != 2 {
		t.Errorf("the next: %v, runs %d", err, runs.Load())
	}
}

// slowProcessor renders with ImagingProcessor once release is closed,
// counting the renders.
type slowProcessor struct {
	release chan struct{}
	renders atomic.Int32
}

func (p *slowProcessor) Process(src io.Reader, name string, style *ImageStyle, anchor imaging.Anchor, focal *FocalPoint) (ProcessedImage, error) {
	p.renders.Add(1)
	<-p.release
	return NewImagingProcessor().Process(src, name, style, anchor, focal)
}

// countingFocal counts the lookups of the focal point (a database query
// on a site).
type countingFocal struct{ lookups atomic.Int32 }

func (f *countingFocal) FocalPoint(context.Context, string) (*FocalPoint, error) {
	f.lookups.Add(1)
	return nil, nil
}

// TestStyledImageMadeOnceInItsTurn - many requests for a missing
// derivative make it once; a request waiting for its turn looks nothing
// up (the focal point is read in the turn); one that leaves doesn't stop
// the derivative from being made.
func TestStyledImageMadeOnceInItsTurn(t *testing.T) {
	ctx := context.Background()
	store := filestore.NewLocal(t.TempDir())
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(ctx, "img/a.png", &buf, filestore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	style, err := NewImageStyle("card", "Card", 10, 10, ResizeModeFill, imaging.Center, 80)
	if err != nil {
		t.Fatal(err)
	}
	style.SetFocal(true)
	proc := &slowProcessor{release: make(chan struct{})}
	svc := NewStyleService(namedStyles{"card": style}, NewStorageRepository(store), proc)
	focal := &countingFocal{}
	svc.SetFocalPoints(focal)

	// Every turn taken: a request waits, looking nothing up, and leaves.
	var leaves []func()
	for range cap(svc.gate) {
		leave, err := svc.gate.enter(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		leaves = append(leaves, leave)
	}
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, _, err := svc.GetStyledImage(short, "card", "img/a.webp"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting for its turn: %v", err)
	}
	if n := focal.lookups.Load(); n != 0 {
		t.Errorf("%d focal lookups before its turn", n)
	}
	for _, leave := range leaves {
		leave()
	}

	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			f, _, err := svc.GetStyledImage(ctx, "card", "img/a.webp")
			if err != nil {
				t.Error(err)
				return
			}
			_ = f.Close()
		})
	}
	for proc.renders.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // the others join it
	close(proc.release)
	wg.Wait()
	if n := proc.renders.Load(); n != 1 {
		t.Errorf("renders = %d, want 1", n)
	}
	if n := focal.lookups.Load(); n != 1 {
		t.Errorf("focal lookups = %d, want 1", n)
	}
}

// TestPreviewURL - a preview not made yet: no URL and nothing made; made
// by GetResizedImageURL: its URL.
func TestPreviewURL(t *testing.T) {
	ctx := context.Background()
	store := filestore.NewLocal(t.TempDir())
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(ctx, "img/a.png", &buf, filestore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	svc := NewResizeService(NewImagingProcessor(), store, "/uploads/", "")
	if url, ok, err := svc.PreviewURL("/uploads/img/a.png", 20, 10); err != nil || ok || url != "" {
		t.Errorf("before: %q %v %v", url, ok, err)
	}
	if ok, _ := filestore.Exists(ctx, store, "resize/img/a-20x10.webp"); ok {
		t.Error("PreviewURL made the preview")
	}
	made, err := svc.GetResizedImageURL("/uploads/img/a.png", 20, 10)
	if err != nil {
		t.Fatal(err)
	}
	if url, ok, err := svc.PreviewURL("/uploads/img/a.png", 20, 10); err != nil || !ok || url != made || url != "/uploads/resize/img/a-20x10.webp" {
		t.Errorf("after: %q %v %v (made %q)", url, ok, err, made)
	}
	if _, _, err := svc.PreviewURL("/uploads/img/a.png", 0, 10); err == nil {
		t.Error("no width: no error")
	}
}

// TestMissingOriginalTakesNoTurn - a derivative of an original that isn't
// there fails at once, every turn taken or not (bots asking for stale
// addresses don't wait in the queue nor hold a turn).
func TestMissingOriginalTakesNoTurn(t *testing.T) {
	style, err := NewImageStyle("card", "Card", 10, 10, ResizeModeFill, imaging.Center, 80)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewStyleService(namedStyles{"card": style}, NewStorageRepository(filestore.NewLocal(t.TempDir())), NewImagingProcessor())
	for range cap(svc.gate) {
		leave, err := svc.gate.enter(context.Background(), 0)
		if err != nil {
			t.Fatal(err)
		}
		defer leave()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, _, err := svc.GetStyledImage(ctx, "card", "img/missing.webp"); !errors.Is(err, ErrOriginalNotFound) {
		t.Errorf("missing original: %v, want ErrOriginalNotFound", err)
	}
}
