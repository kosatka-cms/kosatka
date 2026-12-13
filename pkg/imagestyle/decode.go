package imagestyle

import (
	"image"
	"io"
	"math"
)

// Decode reads a picture in one of the formats registered with the image
// package (this one registers GIF, JPEG, PNG and WebP) and names its
// format, as image.Decode does - but a WebP comes with its own colours.
//
// A WebP keeps its colours as YCbCr of the limited range (luma 16-235,
// chroma 16-240), and its decoders return the planes as they are - the
// one compiled from libwebp for a lossless file too. Go's color.YCbCr is
// JPEG's, of the full range (0-255), so image.Decode alone gives a paler
// picture: black as #101010, white as #ebebeb. Decode an upload with this
// function, not with image.Decode.
func Decode(r io.Reader) (image.Image, string, error) {
	img, format, err := image.Decode(r)
	if err != nil {
		return nil, "", err
	}
	if format == "webp" {
		// The planes are the decoder's own copy: they are changed in place,
		// a large picture takes no second buffer. An animation's frame and
		// a lossless picture decoded as RGB need nothing.
		switch m := img.(type) {
		case *image.YCbCr:
			expandRange(m)
		case *image.NYCbCrA:
			expandRange(&m.YCbCr)
		}
	}
	return img, format, nil
}

// expandRange turns the limited range of m's planes into the full one.
func expandRange(m *image.YCbCr) {
	for i, v := range m.Y {
		m.Y[i] = fullLuma[v]
	}
	for _, plane := range [][]uint8{m.Cb, m.Cr} {
		for i, v := range plane {
			plane[i] = fullChroma[v]
		}
	}
}

// fullLuma, fullChroma - a limited-range value's full-range one: luma
// 16-235 to 0-255, chroma 16-240 to 0-255 around 128 (no colour). What is
// outside the range becomes its end.
var (
	fullLuma   = rangeTable(16, 219, 0)
	fullChroma = rangeTable(128, 224, 128)
)

// rangeTable - the table of v → (v-from)·255/span + to, rounded.
func rangeTable(from, span, to int) (table [256]uint8) {
	for v := range table {
		full := to + int(math.Round(float64(v-from)*255/float64(span)))
		table[v] = uint8(clampInt(full, 0, 255))
	}
	return table
}
