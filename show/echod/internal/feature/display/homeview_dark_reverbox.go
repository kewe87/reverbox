//go:build reverbox && !dot && !spot && !panel

package display

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The browser view and the dark screen (paneldark1, pkg/addonapi/paneldark.go). It is there at once when
// somebody speaks to the device or comes near, since it has been loaded all along:
//
//   - On a dark screen it is offered the panel like on a clock, loads its page behind it, and then stands
//     still until the screen is lit.
//   - The screen is lit over its picture, not over the one of before.
//   - The night puts the screen out under it, and it keeps the panel.
//   - Spoken to while it is still loading, the device waits for it with an empty page, and draws its own
//     only once the view has shown that it does not come.

// panelDarker is the part of the add-on host this needs beside panelAsker.
type panelDarker interface {
	OfferPanelDark(id string) bool
	PanelDrawn(id string) bool
	PanelAwaited(id string) bool
	PanelSeatKept(id string) bool // panelComesBack
}

// Asked for by a type assertion, which fails without a word (panelKeeper).
var _ panelDarker = (*addonhost.Host)(nil)

// panelDrawnLook is how often a screen being lit asks whether the view's picture is there.
const panelDrawnLook = 15 * time.Millisecond

// panelLoadsDark is whether a home view is given the panel on a dark screen.
func (d *Display) panelLoadsDark() bool { return true }

// panelDarkOffer offers the panel to the browser view from a dark screen nothing else wants, and says how
// long until it is to be looked at again: 0 with no such view, or with it up.
func (d *Display) panelDarkOffer(now time.Time) time.Duration {
	d.addon.panel.home.awaited.Store(false)
	chosen := panelHomeChosen()
	h, ok := addonHost().(panelDarker)
	if !ok || chosen == "" {
		return 0
	}
	if d.panelOwned() || d.panelDarkRefused(now) != "" {
		return panelHomeLook
	}
	d.addon.homeFree = true // the offer is not taken back as this frame ends
	if h.OfferPanelDark(chosen) {
		slog.Info("display: offered the panel to the home view on the dark screen", "addon", chosen)
	}
	return panelHomeLook
}

// panelWakeFirst has a view that stood still go on before the screen is lit, and the light wait for its
// picture, no longer than PanelDrawnWithin. Called with the screen just set on and no light on it yet.
func (d *Display) panelWakeFirst() {
	p := &d.addon.panel
	p.mu.Lock()
	owner, paused := p.owner, p.paused
	p.mu.Unlock()
	host := addonHost()
	h, ok := host.(panelDarker)
	if !ok || owner == "" || !paused {
		return
	}
	until := time.Now().Add(addonapi.PanelDrawnWithin)
	p.heldUntil.Store(until.UnixNano())
	d.panelHomeDark(owner)
	go func() {
		began := time.Now()
		drawn := h.PanelDrawn(owner)
		for !drawn && time.Now().Before(until) && host.PanelOwner() == owner {
			time.Sleep(panelDrawnLook)
			drawn = h.PanelDrawn(owner)
		}
		if !p.heldUntil.CompareAndSwap(until.UnixNano(), 0) {
			return // lit anew since: that one's to end
		}
		slog.Info("screen: lit over the home view", "drawn", drawn, "after", time.Since(began).Round(time.Millisecond))
		d.relight(true)
	}()
}

// panelLightHeld is whether the light waits for the view's picture.
func (d *Display) panelLightHeld() bool {
	until := d.addon.panel.heldUntil.Load()
	return until != 0 && time.Now().UnixNano() < until
}

// panelNightOut is whether the night puts the screen out under the browser view rather than take the panel
// from it: where it shows neither a night light nor a clock.
func (d *Display) panelNightOut() bool { return !panelKeepNightLit() }

// panelHomeNight is what the night does to the screen under the browser view, which the clock's own frames
// do else (night): it goes out once nobody has touched or talked to the device for nightIdle, and is lit
// when the night is over. It answers whether the screen is on.
func (d *Display) panelHomeNight(now time.Time, on, busy bool) bool {
	d.mu.Lock()
	view, touched, viewAt := d.view, d.touchedAt, d.viewAt
	d.mu.Unlock()
	if !on {
		if d.night(now, on, view) {
			d.mu.Lock()
			on = d.on
			d.mu.Unlock()
		}
		return on
	}
	if busy || !d.panelNightOut() || !nightNow(now) || d.panelKeepLit() || view.Phase != "" && view.Phase != "idle" ||
		now.Sub(touched) < nightIdle || now.Sub(viewAt) < nightIdle {
		return on
	}
	slog.Info("screen: night, going dark under the home view")
	d.mu.Lock()
	d.nightDark, d.nightGlow = true, false
	d.mu.Unlock()
	d.goDark()
	return false
}

// panelAwaitedFrame is a lit frame in which the browser view is to show a voice turn and is not up yet: an
// empty page for as long as it is worth waiting for, through the answer's words too, which the view would
// have had. 0 is the device's own page, as for anything else that is up.
func (d *Display) panelAwaitedFrame(now time.Time, view voice.State, at time.Time) time.Duration {
	s := &d.addon.panel.home
	if !d.panelAwaits(now, view, at) {
		s.awaited.Store(false)
		return 0
	}
	if !s.awaited.Swap(true) {
		slog.Info("display: waiting for the home view")
		paintGround(d)
	}
	return panelHomeLook / 4
}

func (d *Display) panelAwaits(now time.Time, view voice.State, at time.Time) bool {
	chosen := panelHomeChosen()
	h, ok := addonHost().(panelDarker)
	if !ok || chosen == "" {
		return false
	}
	turn := view.Phase != "" && view.Phase != "idle"
	if turn {
		if due := d.panelKeepDue(now, view.Phase); len(due) != 1 || due[0] != addonapi.KeepVoice {
			return false // it did not answer for the turn, or something rings beside it
		}
	} else if words := view.Heard != "" || view.Reply != "" || view.Failed != ""; !words || now.Sub(at) >= linger() || !d.addon.panel.home.awaited.Load() {
		return false
	}
	if d.panelDarkRefused(now) != "" || !h.PanelAwaited(chosen) {
		return false
	}
	d.addon.homeFree = true // an offer stays open from one frame to the next
	if !turn {
		addonHost().OfferPanel(chosen, d.panelHomeUntouched(now))
	}
	return true
}

// panelDarkRefused is why the panel is not the browser view's to take now whatever light the screen has,
// or "".
func (d *Display) panelDarkRefused(now time.Time) string {
	phase, board := d.panelBusyNow(now)
	due := d.panelKeepDue(now, phase)
	phase, board = d.keptOut(now, phase, board, due)
	if reason := panelPreemptReason(now, phase, board, due...); reason != "" {
		return reason
	}
	if d.panelHomeWanted(now, due...) {
		return addonapi.PanelReasonPreempted
	}
	return ""
}

// panelTakeRefused is why an offered panel is not to be taken after all: a dark screen's has its own rule.
func (d *Display) panelTakeRefused(now time.Time) string {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	if !on {
		return d.panelDarkRefused(now)
	}
	return d.panelHomeRefused(now)
}
