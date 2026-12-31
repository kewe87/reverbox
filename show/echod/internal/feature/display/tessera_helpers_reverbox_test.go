//go:build !dot && !spot && reverbox

package display

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Test files that draw the Tessera page too are not built in this edition (golden_gaps_show_test.go,
// press_test.go). These are the helpers of theirs that other tests use.

func goldenSave(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	dir := os.Getenv("SHOW_PREVIEW")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func goldenDraw(t *testing.T, name string, wide, high int, s scene) *renderer {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, wide, high))
	r := newRenderer(img)
	r.draw(s)
	goldenSave(t, name, img)
	return r
}

func pressDisplay(s scene) *Display {
	d := &Display{r: testRenderer(), poke: make(chan struct{}, 1), on: true}
	d.pressScene(&s, s.now)
	d.r.draw(s)
	return d
}

// pressShown is whether the frame of s at now shows a press.
func pressShown(d *Display, s scene, now time.Time) bool {
	d.pressScene(&s, now)
	return s.press.on
}
