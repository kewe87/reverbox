//go:build !dot && !spot && !panel && !reverbox

package display

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/draw"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Without the reverbox tag the screen shows what it showed: TECHO5's names and pictures, and nothing
// under the Jarvis start's ring.
func TestTecho5OnScreen(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	d := &Display{}
	if got := d.gather(scene{}, time.Time{}).name; got != "TECHO5" {
		t.Errorf("menu name %q", got)
	}
	if got := d.firstRunView(time.Now()).name; got != "TECHO5" {
		t.Errorf("first run name %q", got)
	}
	if got := strings.Join(welcomeLines(), " "); !strings.Contains(got, "TECHO5") {
		t.Errorf("welcome says %q", got)
	}
	if top, _ := c64Banner("basic"); !strings.Contains(top, "TECHO5 BASIC ") {
		t.Errorf("banner %q", top)
	}
	for name, want := range map[string]struct {
		data []byte
		sum  string
	}{
		"logo":  {logoPNG, "28ae3cbfdcb2be295fffc139759c8e7ef44ee2191be23ef9b56415b0181881f3"},
		"start": {startPNG, "9cf5b277461d9e1a007aee466c1e6afaf02112f4d793cdae8fa60ea54e7f0282"},
	} {
		sum := sha256.Sum256(want.data)
		if got := fmt.Sprintf("%x", sum); got != want.sum {
			t.Errorf("the %s picture changed: %s", name, got)
		}
	}
	newJarvisDevice(t)
	for _, size := range []image.Point{{X: 960, Y: 480}, {X: 1280, Y: 800}} {
		r := image.Rectangle{Max: size}
		bg, still, ring := image.NewRGBA(r), image.NewRGBA(r), image.NewRGBA(r)
		draw.Draw(bg, r, skinBgImage(skinPack(), size.X, size.Y), image.Point{}, draw.Src)
		BootStill(still)
		drawSkinStart(ring, 0)
		if !sameWithin(still, ring, r) {
			t.Errorf("%v: the still picture is not the start's first frame", size)
		}
		side := int(jarvisStartRing * float64(min(size.X, size.Y)))
		if !sameWithin(ring, bg, image.Rect(0, (size.Y+side)/2, size.X, size.Y)) {
			t.Errorf("%v: something is written under the ring", size)
		}
	}
}
