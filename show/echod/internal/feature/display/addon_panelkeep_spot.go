//go:build spot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// The Spot's part of a home view keeping the screen (addon_panelkeep.go).

// panelKeepRingsNow is what rings now; a variable for the tests. The Spot has no ringing page to look at.
var panelKeepRingsNow = func(_ *Display, now time.Time) (string, *alarm.Ring, bool) {
	r := ringingNow(now)
	return r.timer, r.alarm, false
}

func (d *Display) panelKeepRings(now time.Time) (string, *alarm.Ring, bool) {
	return panelKeepRingsNow(d, now)
}

// panelKeepNightLit is whether the night puts its clock up, which a view can stand in for; a face that only
// dims at night stays the view's without being claimed.
func panelKeepNightLit() bool { return nightClockOn() }

// panelKeepBoard is what keeps an add-on off the Spot's panel without the ring (display_spot.go).
func (d *Display) panelKeepBoard(time.Time) bool {
	return phone.Get().Busy() || d.firstRunActive() || announce.Get().Recording()
}
