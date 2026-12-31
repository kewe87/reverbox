//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

// Asleep, a pop-up comes up without its chime; awake, with it.
func TestPopupAsleepHasNoChime(t *testing.T) {
	for _, asleep := range []bool{true, false} {
		d := popupTestDisplay(t)
		if err := config.Set().Calendar().PopupSilent(false); err != nil {
			t.Fatal(err)
		}
		if err := config.Set().Screen().Night(""); err != nil {
			t.Fatal(err)
		}
		if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
			t.Fatal(err)
		}
		if err := config.Set().Presence().Asleep(asleep); err != nil {
			t.Fatal(err)
		}
		chimed := make(chan struct{}, 1)
		old := popupChime
		popupChime = func() { chimed <- struct{}{} }
		t.Cleanup(func() { popupChime = old })

		now := time.Date(2026, 1, 26, 14, 50, 0, 0, time.Local)
		d.popupQueue = []hass.Event{{Calendar: "calendar.family", Summary: "Dentist", Start: now.Add(10 * time.Minute), End: now.Add(time.Hour)}}
		d.popupTick(now)
		if d.popupUp() == nil {
			t.Fatalf("asleep %v: the pop-up did not come up", asleep)
		}
		select {
		case <-chimed:
			if asleep {
				t.Error("asleep, the pop-up chimed")
			}
		case <-time.After(500 * time.Millisecond):
			if !asleep {
				t.Error("awake, the pop-up did not chime")
			}
		}
	}
}
