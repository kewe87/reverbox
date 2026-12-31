//go:build !dot && !spot && !panel && reverbox

package display

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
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

// In the Jarvis look the still picture is the mark on the ring's background, and the start writes the
// lettering under its ring until the waiting lines want the room.
func TestReverboxJarvisStart(t *testing.T) {
	newJarvisDevice(t)
	if skin() != skinJarvis {
		t.Fatalf("a new device wears %q", skin())
	}
	for _, size := range []image.Point{{X: 960, Y: 480}, {X: 1280, Y: 800}} {
		r := image.Rectangle{Max: size}
		bg := image.NewRGBA(r)
		draw.Draw(bg, r, skinBgImage(skinPack(), size.X, size.Y), image.Point{}, draw.Src)

		still, first, half, ring := image.NewRGBA(r), image.NewRGBA(r), image.NewRGBA(r), image.NewRGBA(r)
		BootStill(still)
		drawSkinStart(first, 0)
		drawSkinStart(half, startFade/2)
		drawSkinStart(ring, startFade)
		if bytes.Equal(still.Pix, bg.Pix) || !bytes.Equal(still.Pix, first.Pix) {
			t.Errorf("%v: the start does not begin on the still picture", size)
		}
		if bytes.Equal(half.Pix, still.Pix) || bytes.Equal(half.Pix, ring.Pix) {
			t.Errorf("%v: the still picture does not fade into the ring", size)
		}
		// The name stands in the bottom right corner, outside the arcs of the background (the
		// outermost about 0.55 of the height from the middle).
		side := int(jarvisStartRing * float64(min(size.X, size.Y)))
		word := ringWordAt(int(ringWord * float64(side))).Rect.Size()
		at := image.Pt(size.X-size.Y/20, size.Y-size.Y/20).Sub(word)
		if d := math.Hypot(float64(at.X-size.X/2), float64(at.Y-size.Y/2)); d < 0.56*float64(size.Y) {
			t.Errorf("%v: the name is %.0f pixels from the middle, on the arcs", size, d)
		}
		corner := image.Rectangle{Min: at, Max: at.Add(word)}
		if sameWithin(ring, bg, corner) {
			t.Errorf("%v: the name is not written", size)
		}
		late := image.NewRGBA(r)
		drawSkinStart(late, waitingAfter)
		if !sameWithin(late, bg, corner) {
			t.Errorf("%v: the lettering stays once the device says what it waits for", size)
		}
	}
}
