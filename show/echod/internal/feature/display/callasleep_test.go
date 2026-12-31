//go:build !dot && !spot

package display

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// A call that comes in while the Sleep sensor has the device asleep lights nothing; awake, and once
// the call is being talked on, the screen is lit for it as ever.
func TestACallWhileAsleepLightsNothing(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	d := roomLightsDisplay()
	lit := func(phase phone.Phase) bool {
		d.apply(false, 40, false)
		on := d.lightForEvents(time.Now(), false, false, phone.State{Phase: phase, Incoming: true}, ringState{}, false)
		return on && d.on
	}
	if !lit(phone.Ringing) {
		t.Fatal("awake, a call did not light the screen")
	}
	if err := config.Set().Presence().SleepSensor("binary_sensor.asleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if lit(phone.Ringing) {
		t.Error("a call lit the screen of a sleeper")
	}
	if !lit(phone.Talking) {
		t.Error("a call somebody answered did not light the screen")
	}
}
