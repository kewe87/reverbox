//go:build !dot && !spot && !panel && reverbox

package display

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

func decoded(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// The names the screen falls back to, on the menu, in first run, on the welcome card and on the
// Commodore look, are Reverbox's.
func TestReverboxNamesOnScreen(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	d := &Display{}
	said := []string{d.gather(scene{}, time.Time{}).name, d.firstRunView(time.Now()).name, strings.Join(welcomeLines(), " ")}
	top, _ := c64Banner("basic")
	said = append(said, top)
	for _, s := range said {
		if strings.Contains(strings.ToUpper(s), "TECHO5") || !strings.Contains(strings.ToUpper(s), "REVERBOX") {
			t.Errorf("the screen says %q", s)
		}
	}
}

// The start pictures are Reverbox's, and the one under the daemon is the bootloader's.
func TestReverboxStartPictures(t *testing.T) {
	for name, pair := range map[string][2]string{
		"logo": {"assets/reverbox.png", string(logoPNG)}, "start": {"assets/reverbox-start.png", string(startPNG)},
	} {
		want, err := os.ReadFile(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		if string(want) != pair[1] {
			t.Errorf("the %s picture is not %s", name, pair[0])
		}
	}
	// TestSplashSize holds the still picture to startPNG; this holds startPNG to the slot the installers
	// write.
	slot := bootSlot(t, "../../../../tools/boot-logo/cronos-reverbox.bin")
	start := decoded(t, startPNG)
	// It is the middle of the slot's picture, and the rest of that is black.
	size := start.Bounds().Size()
	if size != (image.Point{X: 203, Y: 170}) {
		t.Fatalf("the start picture is %v", size)
	}
	left := (315 - size.X) / 2
	for y := range 170 {
		for x := range 315 {
			want := color.RGBA{A: 255}
			if x >= left && x < left+size.X {
				want = color.RGBAModel.Convert(start.At(x-left, y)).(color.RGBA)
			}
			if got := slot.RGBAAt(x, y); got != want {
				t.Fatalf("pixel %d,%d: the bootloader paints %v, the start picture %v", x, y, got, want)
			}
		}
	}
}

// In the Jarvis look too the start is the bootloader's picture from the first frame to the clock: black,
// the mark where the bootloader paints it, nothing moving around it, and the waiting lines below it.
func TestReverboxJarvisStart(t *testing.T) {
	newJarvisDevice(t)
	if skin() != skinJarvis {
		t.Fatalf("a new device wears %q", skin())
	}
	start := decoded(t, startPNG)
	slot := bootSlot(t, "../../../../tools/boot-logo/cronos-reverbox.bin")
	for _, size := range jarvisSizes {
		r := image.Rectangle{Max: size}
		// The bootloader centers its slot's picture on black.
		want := image.NewRGBA(r)
		draw.Draw(want, r, image.Black, image.Point{}, draw.Src)
		at := r.Max.Sub(slot.Rect.Size()).Div(2)
		draw.Draw(want, slot.Rect.Add(at), slot, slot.Rect.Min, draw.Src)
		mark := start.Bounds().Sub(start.Bounds().Min).Add(r.Max.Sub(start.Bounds().Size()).Div(2))

		still := image.NewRGBA(r)
		BootStill(still)
		if !bytes.Equal(still.Pix, want.Pix) {
			t.Errorf("%v: the still picture is not the bootloader's", size)
		}
		dst := image.NewRGBA(r)
		d, s, loading := newRenderer(dst), newSplash(size.X, size.Y), loadingFrame(dst)
		for _, at := range []time.Duration{0, 500 * time.Millisecond, 3 * time.Second} {
			d.drawSplash(s, at)
			if !bytes.Equal(dst.Pix, want.Pix) {
				t.Errorf("%v: the splash at %v is not the bootloader's picture", size, at)
			}
			loading(at)
			if !bytes.Equal(dst.Pix, want.Pix) {
				t.Errorf("%v: the loading picture at %v is not the bootloader's", size, at)
			}
		}
		d.drawSplash(s, waitingAfter)
		if above := image.Rect(0, 0, size.X, mark.Max.Y); !sameWithin(dst, want, above) {
			t.Errorf("%v: the waiting lines reach into the mark", size)
		}
		if sameWithin(dst, want, image.Rect(0, mark.Max.Y, size.X, size.Y)) {
			t.Errorf("%v: nothing says what the start waits for", size)
		}
	}
}
