package imagestyle

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"reflect"
	"testing"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/webp"
)

// flatColours - the colours the decoding tests paint pictures with: the
// ends of the range, greys and saturated ones.
var flatColours = []color.NRGBA{
	{A: 255},
	{R: 255, G: 255, B: 255, A: 255},
	{R: 0x11, G: 0x11, B: 0x11, A: 255},
	{R: 0x80, G: 0x80, B: 0x80, A: 255},
	{R: 0x1f, G: 0x3f, B: 0xd1, A: 255},
	{R: 255, A: 255},
	{G: 255, A: 255},
	{B: 255, A: 255},
	{R: 0x1f, G: 0x3f, B: 0xd1, A: 128}, // half transparent
}

// flatImage - a 64×48 picture of one colour.
func flatImage(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeWebP(t *testing.T, img image.Image, lossless bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: 95, Lossless: lossless}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// near - whether two colours differ by no more than tolerance in every
// channel.
func near(a, b color.NRGBA, tolerance int) bool {
	for _, d := range []int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B), int(a.A) - int(b.A)} {
		if d > tolerance || d < -tolerance {
			return false
		}
	}
	return true
}

func colourAt(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// TestProcess_webPSourceKeepsColours - a derivative of a WebP has the
// colours the same picture's PNG gives. The style is a JPEG one: its
// output is read back without the WebP decoder under test.
func TestProcess_webPSourceKeepsColours(t *testing.T) {
	style, err := NewImageStyle("card", "Card", 32, 24, ResizeModeFill, imaging.Center, 95)
	if err != nil {
		t.Fatal(err)
	}
	style.SetFormat(FormatJPEG)
	derivative := func(src []byte, name string) color.NRGBA {
		t.Helper()
		out, err := NewImagingProcessor().Process(bytes.NewReader(src), name, style, style.Anchor(), nil)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out.Data))
		if err != nil {
			t.Fatal(err)
		}
		return colourAt(img, 16, 12)
	}
	for _, c := range flatColours {
		img := flatImage(c)
		want := derivative(encodePNG(t, img), "a.png")
		for name, lossless := range map[string]bool{"lossy": false, "lossless": true} {
			if got := derivative(encodeWebP(t, img, lossless), "a.webp"); !near(got, want, 3) {
				t.Errorf("%v, a %s WebP: the derivative is %v, a PNG's %v", c, name, got, want)
			}
		}
	}
}

// TestDecode_webPColours - the pixels of a decoded WebP are the painted
// ones, its transparency too.
func TestDecode_webPColours(t *testing.T) {
	for _, c := range flatColours {
		for name, lossless := range map[string]bool{"lossy": false, "lossless": true} {
			img, format, err := Decode(bytes.NewReader(encodeWebP(t, flatImage(c), lossless)))
			if err != nil || format != "webp" {
				t.Fatalf("%v, %s: format %q, %v", c, name, format, err)
			}
			if got := colourAt(img, 30, 20); !near(got, c, 2) {
				t.Errorf("%v, %s: decoded as %v", c, name, got)
			}
		}
	}
}

// TestDecode_animatedWebP - the first frame of an animation: its decoder
// gives RGB, which must stay as it is.
func TestDecode_animatedWebP(t *testing.T) {
	c := color.NRGBA{R: 0x1f, G: 0x3f, B: 0xd1, A: 255}
	var buf bytes.Buffer
	anim := &webp.WEBP{Image: []image.Image{flatImage(c), flatImage(color.NRGBA{A: 255})}, Delay: []int{100, 100}}
	if err := webp.EncodeAll(&buf, anim, webp.Options{Lossless: true}); err != nil {
		t.Fatal(err)
	}
	img, _, err := Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := colourAt(img, 30, 20); got != c {
		t.Errorf("decoded as %v, want %v", got, c)
	}
}

// TestDecode_otherFormatsUnchanged - a picture of another format is what
// image.Decode gives: a JPEG's YCbCr is of the full range already.
func TestDecode_otherFormatsUnchanged(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := range 48 {
		for x := range 64 {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 5), B: uint8(x * y), A: 255})
		}
	}
	var asJPEG, asGIF bytes.Buffer
	if err := jpeg.Encode(&asJPEG, src, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&asGIF, src, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"jpeg": asJPEG.Bytes(), "gif": asGIF.Bytes(), "png": encodePNG(t, src)} {
		want, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		got, format, err := Decode(bytes.NewReader(data))
		if err != nil || format != name {
			t.Fatalf("%s: format %q, %v", name, format, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the pixels differ from image.Decode's", name)
		}
	}
}
