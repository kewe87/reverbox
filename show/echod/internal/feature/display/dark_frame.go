//go:build !dot && !spot

package display

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

// A dark screen still has a frame in the framebuffer, and that is what is seen the moment the screen is
// lit, before the next one is drawn. At the start that was the mark: a device that started with its screen
// out kept it there until somebody spoke to it, hours later.

// splashLook is how often a dark screen asks whether the splash is over.
const splashLook = time.Second

// paintGround draws darkGround and nothing else; a variable, for tests, which have no panel.
var paintGround = func(d *Display) {
	if d.dev == nil || d.r == nil {
		return
	}
	fillCanvas(d.r.dst, darkGround)
	d.deckDrawn, d.clockDrawn = "", "" // the canvas is no longer the page either was drawn on
	if err := d.dev.Present(); err != nil {
		slog.Warn("presenting the frame failed", "err", err)
	}
}

// splashTick is whether the splash is up at now, and since when; ringing is something ringing. It ends it
// once it gives way, on a dark screen as on a lit one.
//
// The splash ends once Home Assistant is listening. A ring ends it whatever else is or is not ready: an
// alarm going off behind a logo is a screen that will not say what is making the noise or where to press
// to stop it. So does the Wi-Fi page, which opens by itself on a device with no address, over a splash
// that would otherwise wait for a Home Assistant it cannot reach. And so does a Home Assistant that does
// not come, with access to one or without: the clock, the alarms and the settings, the way to the setup
// page among them, were all behind the logo (splashGivesWay).
func (d *Display) splashTick(now time.Time, ringing bool) (bool, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	started := d.started
	if !d.booting {
		return false, started
	}
	if !d.tried && hass.Get().Ready() && now.Sub(started) >= splashMin {
		d.tried = true
		safe.Go("asking Home Assistant whether it takes the token", func() { _, _ = hass.Get().Fetch("/api/") })
	}
	ends, why := splashGivesWay(now.Sub(started), homeAssistantHere(), ringing, d.wifiOpen,
		hass.Get().Ready(), hass.Get().Refused(), asksAtDevice())
	if !ends {
		return true, started
	}
	d.booting = false
	if why == "done" {
		slog.Info("splash done", "after", now.Sub(started).Round(time.Millisecond), "lit", d.on)
	} else {
		slog.Info("splash cut short: "+why, "after", now.Sub(started).Round(time.Millisecond), "lit", d.on)
	}
	return false, started
}

// darkNext is a dark screen's frame: what there is to do behind it, and how long until the next one is
// due, no longer than wait. The splash is painted over at once and ends as on a lit screen.
func (d *Display) darkNext(now time.Time, ringing bool, wait time.Duration) time.Duration {
	if d.booting && !d.splashOut {
		d.splashOut = true
		paintGround(d)
	}
	if booting, _ := d.splashTick(now, ringing); booting {
		return min(wait, splashLook)
	}
	if look := d.panelDarkOffer(now); look > 0 {
		return min(wait, look)
	}
	return wait
}

// panelWait is how long until the next look at a panel an add-on has: on a dark screen nothing moves, and
// what has to be seen wakes the loop.
func (d *Display) panelWait() time.Duration {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	d.addon.panel.mu.Lock()
	still := !on && d.addon.panel.paused
	d.addon.panel.mu.Unlock()
	if still {
		return time.Second
	}
	return 250 * time.Millisecond
}
