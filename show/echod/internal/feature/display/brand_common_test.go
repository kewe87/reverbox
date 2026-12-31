//go:build !dot && !spot && !panel

package display

import (
	"bytes"
	"compress/zlib"
	"image"
	"io"
	"os"
	"testing"
)

// sameWithin is whether a and b show the same within r.
func sameWithin(a, b *image.RGBA, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		from, to := a.PixOffset(r.Min.X, y), a.PixOffset(r.Max.X, y)
		if !bytes.Equal(a.Pix[from:to], b.Pix[from:to]) {
			return false
		}
	}
	return true
}

// bootSlot is the picture in a boot logo slot file: a 12-byte header and zlib of 315x170 BGRA.
func bootSlot(t *testing.T, path string) *image.RGBA {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zlib.NewReader(bytes.NewReader(data[12:]))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 315, 170))
	if len(raw) != len(img.Pix) {
		t.Fatalf("%s holds %d bytes, not %d", path, len(raw), len(img.Pix))
	}
	for i := 0; i < len(raw); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = raw[i+2], raw[i+1], raw[i], raw[i+3]
	}
	return img
}
