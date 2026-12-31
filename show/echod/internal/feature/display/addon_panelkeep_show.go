//go:build !dot && !spot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
)

// The Show's part of a home view keeping the screen (addon_panelkeep.go).

// panelKeepRings is what rings now; a variable for the tests.
var panelKeepRingsNow = func(d *Display, now time.Time) (string, *alarm.Ring, bool) {
	r := d.ringing(now)
	return r.timer, r.alarm, r.preview
}

func (d *Display) panelKeepRings(now time.Time) (string, *alarm.Ring, bool) {
	return panelKeepRingsNow(d, now)
}

// panelKeepNightLit is whether the night shows a night light or clock, which a view can stand in for.
func panelKeepNightLit() bool { return config.Get().Screen.NightLight }

// panelKeepBoard is panelBoardBusy without the ring.
func (d *Display) panelKeepBoard(now time.Time) bool {
	d.mu.Lock()
	update := d.updateShown(now)
	d.mu.Unlock()
	return d.panelBoardBusy(false, update)
}
