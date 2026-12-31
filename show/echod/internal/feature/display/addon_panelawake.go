//go:build !dot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view's page that keeps the screen awake (panelawake1, addonapi/panelawake.go): no dimming after
// idle and no going out for an empty room. What the Sleep and Home sensors, the night and a person
// switching the screen off do to it is as ever.

// panelAwaker is the part of the add-on host that says the home view asks for it.
type panelAwaker interface{ PanelAwake() bool }

// Asked for by a type assertion, which fails without a word (panelKeeper).
var _ panelAwaker = (*addonhost.Host)(nil)

// awakeRun is one stretch of a page asking: it began at since and was last seen at seen. One that stops
// for longer than a panel.awake holds is over; a shorter gap, a voice turn say, does not start it anew.
type awakeRun struct{ since, seen time.Time }

// viewAwake is whether the home view's page keeps the screen awake now. It holds no longer than
// PanelAwakeUntouched past the last touch, or past the start of the asking where that is later: a page
// brought up by voice has its full time on a screen nobody has touched all day.
func (d *Display) viewAwake(now time.Time) bool {
	h, ok := addonHost().(panelAwaker)
	if !ok || !h.PanelAwake() {
		return false
	}
	d.mu.Lock()
	from := d.touchedAt
	d.mu.Unlock()
	p := &d.addon.panel
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.awake.since.IsZero() || now.Sub(p.awake.seen) >= addonapi.PanelAwakeFor {
		p.awake.since = now
	}
	p.awake.seen = now
	if p.awake.since.After(from) {
		from = p.awake.since
	}
	return now.Sub(from) < addonapi.PanelAwakeUntouched
}
