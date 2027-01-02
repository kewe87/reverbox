//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"
)

// groundDisplay is a dark display without a panel, counting the times its framebuffer is painted over.
func groundDisplay(t *testing.T) (*Display, *int) {
	t.Helper()
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	n := 0
	old := paintGround
	t.Cleanup(func() { paintGround = old })
	paintGround = func(*Display) { n++ }
	d := &Display{poke: make(chan struct{}, 1), r: newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))}
	d.view.Phase = "idle"
	return d, &n
}

// A device that starts with its screen out is rid of the mark while it is out: it goes from the
// framebuffer with the first frame, and the splash ends by its own rule, so neither is there when
// somebody has the screen lit hours later.
func TestTheSplashEndsOnADarkScreen(t *testing.T) {
	d, painted := groundDisplay(t)
	d.booting, d.started = true, time.Now()
	if wait := d.frame(); wait > splashLook {
		t.Errorf("the next look at the splash is %s off", wait)
	}
	if *painted != 1 || !d.booting {
		t.Fatalf("painted over %d times, booting %v; want once, and still", *painted, d.booting)
	}
	d.frame()
	d.started = time.Now().Add(-noHomeAssistantWait)
	wait := d.frame()
	if d.booting {
		t.Error("still the splash, long after it gives way on a lit screen")
	}
	if *painted != 1 {
		t.Errorf("painted over %d times, want once", *painted)
	}
	if wait < time.Minute {
		t.Errorf("a dark screen with no splash looks again after %s", wait)
	}
}
