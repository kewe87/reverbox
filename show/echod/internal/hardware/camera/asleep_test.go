//go:build !dot && !panel

package camera

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// A device asleep keeps the camera off: Acquire refuses, and the run loop's reason names it.
func TestSleepHoldsTheCameraOff(t *testing.T) {
	c := offDevice(t, func(stop, stopped chan struct{}) { close(stopped) })
	was := coverClosed
	coverClosed = func() bool { return false }
	t.Cleanup(func() { coverClosed = was })
	restore := config.UseWithRestore(filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(restore)
	if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if why := heldOff(); why != "asleep" {
		t.Errorf("heldOff() = %q, want asleep", why)
	}
	if _, err := c.Acquire(); err == nil || !strings.Contains(err.Error(), "asleep") {
		t.Errorf("Acquire while asleep: %v, want a refusal that says so", err)
	}
	if err := config.Set().Presence().Asleep(false); err != nil {
		t.Fatal(err)
	}
	if why := heldOff(); why != "" {
		t.Errorf("heldOff() = %q after waking", why)
	}
}
