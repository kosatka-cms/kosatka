package htmlimages

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/disintegration/imaging"
	"github.com/kosatka-cms/kosatka/pkg/filestore"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

func TestProcessImages_dimensionsFromStyle(t *testing.T) {
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(t.TempDir()), "/uploads/", ""))

	in := `<p><img src="/uploads/u2793/invincible.jpg" style="float:right; height:455px; margin:2px 5px; width:300px" alt=""></p>`
	out := cp.ProcessImages(in)

	if !strings.Contains(out, `width="300"`) {
		t.Fatalf("expected width attribute, got: %s", out)
	}
	if !strings.Contains(out, `height="455"`) {
		t.Fatalf("expected height attribute, got: %s", out)
	}
}

func TestProcessImages_existingAttrsAndResize(t *testing.T) {
	base := t.TempDir()
	imgPath := filepath.Join(base, "foo.jpg")
	img := imaging.New(400, 600, color.White)
	if err := imaging.Save(img, imgPath, imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}

	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	src := "/uploads/foo.jpg"
	in := `<img src="` + src + `" width="220" height="335" alt="test">`
	out := settle(cp, func() string { return cp.ProcessImages(in) })

	if !strings.Contains(out, `width="220"`) || !strings.Contains(out, `height="335"`) {
		t.Fatalf("expected width/height attributes, got: %s", out)
	}
	if !strings.Contains(out, `foo-220x335.webp`) {
		t.Fatalf("expected resized src, got: %s", out)
	}
	if !strings.Contains(out, `class="content-image-link"`) {
		t.Fatalf("expected lightbox link wrapper, got: %s", out)
	}

	resizedPath := filepath.Join(base, "resize", "foo-220x335.webp")
	if _, err := os.Stat(resizedPath); err != nil {
		t.Fatalf("resized file not created: %v", err)
	}
}

// TestProcessImages_onlyWidthDerivesHeightFromAspectRatio: an image resized
// in the editor (only width="300", no height) keeps its width and gets the
// height from the original's aspect ratio instead of the full native size.
func TestProcessImages_onlyWidthDerivesHeightFromAspectRatio(t *testing.T) {
	base := t.TempDir()
	imgPath := filepath.Join(base, "foo.jpg")
	img := imaging.New(400, 600, color.White) // native aspect ratio 400:600 = 2:3
	if err := imaging.Save(img, imgPath, imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}

	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	src := "/uploads/foo.jpg"
	in := `<img src="` + src + `" width="300" alt="test">`
	out := cp.ProcessImages(in)

	if !strings.Contains(out, `width="300"`) {
		t.Fatalf("expected the given width to survive, got: %s", out)
	}
	if !strings.Contains(out, `height="450"`) {
		t.Fatalf("expected height derived from the original 400x600 aspect ratio (300*600/400=450), got: %s", out)
	}
}

func TestProcessImages_onlyHeightDerivesWidthFromAspectRatio(t *testing.T) {
	base := t.TempDir()
	imgPath := filepath.Join(base, "foo.jpg")
	img := imaging.New(400, 600, color.White)
	if err := imaging.Save(img, imgPath, imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}

	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	src := "/uploads/foo.jpg"
	in := `<img src="` + src + `" height="300" alt="test">`
	out := cp.ProcessImages(in)

	if !strings.Contains(out, `height="300"`) {
		t.Fatalf("expected the given height to survive, got: %s", out)
	}
	if !strings.Contains(out, `width="200"`) {
		t.Fatalf("expected width derived from the original 400x600 aspect ratio (300*400/600=200), got: %s", out)
	}
}

// TestProcessImages_lightboxOnlyForLarger - an image shown at its
// original's size (or larger) gets its preview but no lightbox link:
// there is nothing more to see; a smaller one keeps the link.
func TestProcessImages_lightboxOnlyForLarger(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(600, 260, color.White), filepath.Join(base, "same.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	for _, tc := range []struct {
		in   string
		link bool
	}{
		{`<img src="/uploads/same.jpg" width="600" height="260" alt="">`, false},
		{`<img src="/uploads/same.jpg" style="width: 600px; height: 260px;" alt="">`, false},
		{`<img src="/uploads/same.jpg" width="300" alt="">`, true},
	} {
		out := settle(cp, func() string { return cp.ProcessImages(tc.in) })
		if strings.Contains(out, "content-image-link") != tc.link || !strings.Contains(out, ".webp") {
			t.Errorf("%s → %s (link wanted: %v)", tc.in, out, tc.link)
		}
	}
}

// TestProcessImages_lightbox - with SetLightbox the link opens what it
// gives (a large copy, its size); where it declines, the original.
func TestProcessImages_lightbox(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(3000, 2000, color.White), filepath.Join(base, "big.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	var seen string
	cp.SetLightbox(func(src string, w, h int) (string, int, int, bool) {
		seen = fmt.Sprintf("%s %dx%d", src, w, h)
		return "/uploads/styles/lightbox/big.webp", 2048, 1365, true
	})
	out := settle(cp, func() string { return cp.ProcessImages(`<img src="/uploads/big.jpg" width="600" alt="">`) })
	if seen != "/uploads/big.jpg 3000x2000" || !strings.Contains(out, `href="/uploads/styles/lightbox/big.webp"`) || !strings.Contains(out, `data-pswp-width="2048"`) || !strings.Contains(out, `data-pswp-height="1365"`) {
		t.Errorf("asked %q, got %s", seen, out)
	}
	cp = NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	cp.SetLightbox(func(string, int, int) (string, int, int, bool) { return "", 0, 0, false })
	if out := settle(cp, func() string { return cp.ProcessImages(`<img src="/uploads/big.jpg" width="600" alt="">`) }); !strings.Contains(out, `href="/uploads/big.jpg"`) || !strings.Contains(out, `data-pswp-width="3000"`) {
		t.Errorf("declined: %s", out)
	}
}

func TestProcessImages_noDimensionsUnchanged(t *testing.T) {
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(t.TempDir()), "/uploads/", ""))

	in := `<img src="/uploads/foo.jpg" alt="test">`
	out := cp.ProcessImages(in)

	if strings.Contains(out, `width="`) || strings.Contains(out, `height="`) {
		t.Fatalf("expected no dimension attributes, got: %s", out)
	}
	if strings.Contains(out, `content-image-link`) {
		t.Fatalf("expected no link wrapper, got: %s", out)
	}
}

// TestProcessImagesKeepsEmbedsAndBreakMarker - the render-time pass keeps
// what the save-time sanitizer let through: an iframe embed and the
// <!--break--> cut.
func TestProcessImagesKeepsEmbedsAndBreakMarker(t *testing.T) {
	in := `<p>Teaser</p><!--break--><p><iframe width="560" height="315" src="https://www.youtube.com/embed/abc" allowfullscreen=""></iframe></p>`
	out := (&ContentProcessor{}).ProcessImages(in)
	for _, want := range []string{`<!--break-->`, `<iframe width="560" height="315" src="https://www.youtube.com/embed/abc" allowfullscreen=""></iframe>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

// TestProcessImages_storeURL - with a store serving its files itself, the
// preview and the link to the original use its address.
func TestProcessImages_storeURL(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(400, 600, color.White), filepath.Join(base, "foo.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", "https://cdn.example.com/f/"))
	out := settle(cp, func() string { return cp.ProcessImages(`<img src="/uploads/foo.jpg" width="200" height="300">`) })
	if !strings.Contains(out, `src="https://cdn.example.com/f/resize/foo-200x300.webp"`) || !strings.Contains(out, `href="https://cdn.example.com/f/foo.jpg"`) {
		t.Fatalf("got: %s", out)
	}
}

// TestProcessImagesKeepsTheText - a text rewritten once is answered again
// without the store (its images gone meanwhile change nothing) until
// Forget; a text whose image failed isn't kept: once the image is there,
// the next call rewrites it.
func TestProcessImagesKeepsTheText(t *testing.T) {
	base := t.TempDir()
	imgPath := filepath.Join(base, "foo.jpg")
	if err := imaging.Save(imaging.New(400, 600, color.White), imgPath, imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	in := `<p><img src="/uploads/foo.jpg" width="200"></p>`
	first := settle(cp, func() string { return cp.ProcessImages(in) })
	if !strings.Contains(first, "foo-200x300.webp") {
		t.Fatalf("rewritten: %s", first)
	}
	if err := os.RemoveAll(base); err != nil {
		t.Fatal(err)
	}
	if again := cp.ProcessImages(in); again != first {
		t.Errorf("kept: %s, want %s", again, first)
	}
	cp.Forget()
	if forgotten := cp.ProcessImages(in); strings.Contains(forgotten, "200x300") {
		t.Errorf("after Forget, without the image: %s", forgotten)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := imaging.Save(imaging.New(400, 600, color.White), imgPath, imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	if later := settle(cp, func() string { return cp.ProcessImages(in) }); !strings.Contains(later, "foo-200x300.webp") {
		t.Errorf("the failed text was kept: %s", later)
	}
}

// TestProcessImagesLazyLoading - every image but the text's first, local
// or not, loads lazily and decodes off the main thread; an image's own
// loading or decoding stays.
func TestProcessImagesLazyLoading(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(400, 600, color.White), filepath.Join(base, "foo.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	in := `<p><img src="https://example.com/first.jpg" alt="1"></p>` +
		`<p><a href="/page"><img src="/uploads/foo.jpg" width="200" alt="2"></a></p>` +
		`<p><img src="https://example.com/third.jpg" alt="3"></p>` +
		`<p><img src="https://example.com/fourth.jpg" loading="eager" decoding="sync" alt="4"></p>`
	out := settle(cp, func() string { return cp.ProcessImages(in) })
	for _, want := range []string{
		`<img src="https://example.com/first.jpg" alt="1"/>`,
		`<img src="/uploads/resize/foo-200x300.webp" width="200" alt="2" loading="lazy" decoding="async" height="300"/>`,
		`<img src="https://example.com/third.jpg" alt="3" loading="lazy" decoding="async"/>`,
		`<img src="https://example.com/fourth.jpg" loading="eager" decoding="sync" alt="4"/>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

// TestProcessImagesAlt - an image without alt text (none or an empty one)
// gets its title, else the given alt; its own alt stays; the lightbox
// caption is still only the image's own text; the same text with another
// alt is another result; alt "" adds none.
func TestProcessImagesAlt(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(400, 600, color.White), filepath.Join(base, "foo.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	in := `<p><img src="https://example.com/a.jpg"></p>` +
		`<p><img src="https://example.com/b.jpg" alt=""></p>` +
		`<p><img src="https://example.com/c.jpg" alt="Own"></p>` +
		`<p><img src="https://example.com/d.jpg" alt=" " title="On the roof"></p>` +
		`<p><img src="/uploads/foo.jpg" width="200" alt=""></p>`
	out := settle(cp, func() string { return cp.ProcessImagesAlt(in, "Night Owl") })
	for _, want := range []string{
		`<img src="https://example.com/a.jpg" alt="Night Owl"/>`,
		`<img src="https://example.com/b.jpg" alt="Night Owl" loading="lazy" decoding="async"/>`,
		`<img src="https://example.com/c.jpg" alt="Own" loading="lazy" decoding="async"/>`,
		`<img src="https://example.com/d.jpg" alt="On the roof" title="On the roof" loading="lazy" decoding="async"/>`,
		`alt="Night Owl"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if strings.Contains(out, "data-pswp-caption-html") {
		t.Errorf("a caption made of the added alt: %s", out)
	}
	if plain := cp.ProcessImages(in); strings.Contains(plain, "Night Owl") || !strings.Contains(plain, `<img src="https://example.com/b.jpg" alt=""`) {
		t.Errorf("without alt: %s", plain)
	}
	if other := cp.ProcessImagesAlt(in, "Day Owl"); !strings.Contains(other, `alt="Day Owl"`) {
		t.Errorf("another alt: %s", other)
	}
}

// settle - what process gives once the previews it asked for are made.
func settle(cp *ContentProcessor, process func() string) string {
	process()
	cp.previews.wait()
	return process()
}

// TestProcessImagesPreviewInBackground - a preview not made yet isn't made
// while the text is rewritten: the image stays the original (at the size
// shown), the text isn't kept, and the preview is made in the background,
// once for the texts asking for it; the next rewrite links it.
func TestProcessImagesPreviewInBackground(t *testing.T) {
	base := t.TempDir()
	if err := imaging.Save(imaging.New(400, 600, color.White), filepath.Join(base, "foo.jpg"), imaging.JPEGQuality(85)); err != nil {
		t.Fatal(err)
	}
	cp := NewContentProcessor(imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(base), "/uploads/", ""))
	in := `<p><img src="/uploads/foo.jpg" width="200"></p>`
	first := cp.ProcessImages(in)
	if !strings.Contains(first, `src="/uploads/foo.jpg"`) || !strings.Contains(first, `height="300"`) || strings.Contains(first, "content-image-link") {
		t.Errorf("before its preview: %s", first)
	}
	cp.ProcessImagesAlt(in, "Owl") // the same preview, asked for again
	cp.previews.wait()
	if _, err := os.Stat(filepath.Join(base, "resize", "foo-200x300.webp")); err != nil {
		t.Fatalf("the preview isn't made: %v", err)
	}
	if next := cp.ProcessImages(in); !strings.Contains(next, "foo-200x300.webp") || !strings.Contains(next, "content-image-link") {
		t.Errorf("after its preview: %s", next)
	}
}

// TestPreviewQueue - a job queued twice is made once; a full queue takes
// none; one refused for want of a turn (imagestyle.ErrBusy) is made
// later.
func TestPreviewQueue(t *testing.T) {
	var q previewQueue
	release := make(chan struct{})
	var mu sync.Mutex
	made := map[previewJob]int{}
	busyOnce := true
	makePreview := func(job previewJob) error {
		<-release
		mu.Lock()
		defer mu.Unlock()
		if job.src == "busy" && busyOnce {
			busyOnce = false
			return imagestyle.ErrBusy
		}
		made[job]++
		return nil
	}
	a := previewJob{src: "a", width: 1, height: 1}
	q.add(a, makePreview)
	q.add(a, makePreview)
	q.add(previewJob{src: "busy", width: 1, height: 1}, makePreview)
	for i := range previewQueueMax {
		q.add(previewJob{src: "fill", width: i + 1, height: 1}, makePreview)
	}
	q.mu.Lock()
	queued := len(q.queued)
	q.mu.Unlock()
	if queued != previewQueueMax {
		t.Errorf("queued %d, want at most %d", queued, previewQueueMax)
	}
	close(release)
	q.wait()
	if made[a] != 1 || made[previewJob{src: "busy", width: 1, height: 1}] != 1 {
		t.Errorf("made %d times a, %d times the busy one", made[a], made[previewJob{src: "busy", width: 1, height: 1}])
	}
	if len(q.queued) != 0 || q.done != nil {
		t.Errorf("left: %d queued, running %v", len(q.queued), q.done != nil)
	}
}
