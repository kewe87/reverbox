//go:build !dot

package display

import (
	"log/slog"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/btaudio"
	"github.com/HuskerMinion/techo5/echod/internal/feature/remind"
	"github.com/HuskerMinion/techo5/echod/internal/feature/video"
	"github.com/HuskerMinion/techo5/echod/internal/lib/keepawake"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Home views (panelhome1, pkg/addonapi/panelhome.go): an add-on granted panel.home is a choice of Clock
// style like a home face, saved the same way, but runs its own display on the panel instead of having a
// scene drawn. The clock is what is up without it: whenever a frame would draw the plain clock and
// nothing wants the screen, the add-on is offered the panel, and the Classic clock holds its place until
// it answers. What takes the screen from the clock takes the panel back from it.

const (
	// panelHomeLook is how soon the clock is looked at again while a home view is chosen and not up.
	panelHomeLook = time.Second
	// panelHomeWait is how long the screen is left alone after a person put a home view away before it
	// is offered again, where the device is set never to go back to the clock by itself.
	panelHomeWait = 10 * time.Minute
)

// panelHomeOf is whether a ClockStyle value names an installed add-on that runs its own display.
func panelHomeOf(value string) (string, bool) {
	id, ok := addonFaceID(value)
	if !ok {
		return "", false
	}
	t := addonFacesNow.Load()
	return id, t != nil && t.panels[id]
}

// drawnStyles is the styles in list the device draws: a home view takes the panel over, so a swipe or
// auto-cycle neither turns to one nor has it among the faces to choose for that.
func drawnStyles(list []clockStyleChoice) []clockStyleChoice {
	views := false
	for _, c := range list {
		if _, ok := panelHomeOf(c.value); ok {
			views = true
			break
		}
	}
	if !views {
		return list
	}
	out := make([]clockStyleChoice, 0, len(list))
	for _, c := range list {
		if _, ok := panelHomeOf(c.value); !ok {
			out = append(out, c)
		}
	}
	return out
}

// panelHomeBegin tells the host of a new choice as a frame begins, ahead of anything the frame decides
// about the panel: one no longer chosen gives it back in this frame.
func (d *Display) panelHomeBegin() {
	d.addon.homeFree = false
	chosen := panelHomeChosen()
	if chosen == d.addon.homeTold {
		return
	}
	h := addonHost()
	if h == nil {
		return
	}
	d.addon.homeTold = chosen
	h.SetPanelHome(chosen)
}

// panelHomeOffer offers the panel to the chosen add-on from a frame whose page is the plain clock (free),
// and says whether to look again soon: a home view is chosen and not up.
func (d *Display) panelHomeOffer(now time.Time, free bool) bool {
	chosen, h := panelHomeChosen(), addonHost()
	if h == nil || d.panelOwned() {
		return false
	}
	// A covered page that waits to come back has the screen before the home view does.
	kept := ""
	resumer, ok := h.(panelResumer)
	if ok {
		kept = resumer.PanelKeptSeat()
	}
	if chosen == "" && kept == "" {
		return false
	}
	// What would take the panel back in the next frame keeps it from being offered in this one.
	if !free || d.panelHomeRefused(now) != "" {
		return true
	}
	d.addon.homeFree = true
	if kept != "" {
		if resumer.OfferResume(kept) {
			slog.Info("display: offered the panel back to the covered add-on", "addon", kept)
		}
		return true
	}
	if h.OfferPanel(chosen, d.panelHomeUntouched(now)) {
		slog.Info("display: offered the panel to the home view", "addon", chosen)
	}
	return true
}

// panelHomeSettle takes an open offer back as a frame ends in which the screen was not free.
func (d *Display) panelHomeSettle() {
	if d.addon.homeFree {
		return
	}
	h := addonHost()
	if h == nil || d.panelOwned() {
		return
	}
	if d.addon.homeTold != "" {
		h.WithdrawPanelOffer()
	}
	if r, ok := h.(panelResumer); ok {
		r.WithdrawResumeOffer()
	}
}

// panelResumer is the part of the add-on host that brings a covered panel back (panelresume1).
type panelResumer interface {
	PanelKeptSeat() string
	OfferResume(id string) bool
	WithdrawResumeOffer()
}

// Asked for by a type assertion, which fails without a word.
var _ panelResumer = (*addonhost.Host)(nil)

// panelHomeRefused is why the panel is not a home view's to take now, or "".
func (d *Display) panelHomeRefused(now time.Time) string {
	// A home view that shows the night itself is offered the panel in it, over the night light.
	night := d.panelKeepNightOffer(now)
	phase, board := d.panelBusyNow(now)
	// What the home view is to be brought up for does not keep it off the screen, dark or not
	// (homeview_reverbox.go; nothing in the other editions).
	due := d.panelKeepDue(now, phase)
	d.mu.Lock()
	on := d.on
	lit := on && (!d.nightGlow || night)
	d.mu.Unlock()
	switch {
	case !on || !lit && len(due) == 0:
		return addonapi.PanelReasonDevice
	case nightNow(now) && nightTakesScreen() && !night && len(due) == 0:
		return addonapi.PanelReasonNight
	}
	phase, board = d.keptOut(now, phase, board, due)
	if reason := panelPreemptReason(now, phase, board, due...); reason != "" {
		return reason
	}
	if d.panelHomeWanted(now, due...) {
		return addonapi.PanelReasonPreempted
	}
	return ""
}

// panelHomeReason is why a home view gives the panel back now, beside what takes it from every add-on
// (panelPreemptReason), or "". The night takes the screen from it as from any page, once nobody has
// touched or talked to the device for nightIdle.
func (d *Display) panelHomeReason(now time.Time, kept ...string) string {
	if d.panelHomeWanted(now, kept...) {
		return addonapi.PanelReasonPreempted
	}
	d.mu.Lock()
	on, touched, viewAt := d.on, d.touchedAt, d.viewAt
	d.mu.Unlock()
	if !on && d.panelLoadsDark() || d.panelNightOut() {
		return "" // the night has the screen out, or puts it out, with the view behind it
	}
	if nightNow(now) && nightTakesScreen() && now.Sub(touched) >= nightIdle && now.Sub(viewAt) >= nightIdle && !panelStreamActive() && !slices.Contains(kept, addonapi.KeepNight) {
		return addonapi.PanelReasonNight
	}
	return ""
}

// panelHomeWanted is whether something of the device's own wants the screen that an add-on opened by hand
// keeps it from: an announcement, a reminder, a notification, a camera, the light before an alarm, a page
// asked for or a menu. What a home view shows itself (kept, addon_panelkeep.go) is not among it.
func (d *Display) panelHomeWanted(now time.Time, kept ...string) bool {
	if _, up := panelAnnouncement(); up && !slices.Contains(kept, addonapi.KeepAnnounce) {
		return true
	}
	if _, up := remind.Get().Showing(); up {
		return true
	}
	if _, up := panelNotifyCard(); up && !slices.Contains(kept, addonapi.KeepNotify) {
		return true
	}
	if v, up := panelCameraView(); up && !panelDoorKept(kept, now, v) {
		return true
	}
	if vs := video.Get().State(); vs.Active() && !vs.Stream {
		return true
	}
	if d.wakeLight(now) > 0 || btaudio.Get().State().Pairing || addonHoldingNow() {
		return true
	}
	d.mu.Lock()
	page := d.addon.page != "" || d.dash || now.Before(d.weatherUntil) || now.Before(d.calUntil) || now.Before(d.alertUntil)
	d.mu.Unlock()
	return page || d.panelHomeMenu()
}

// panelHomeTicks runs, for a frame a home view has the panel in, what the clock's own frames would have
// run: the screen goes out and dims under it by the same rules.
func (d *Display) panelHomeTicks(now time.Time, kept ...string) {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	busy, night := keepawake.Held() || panelStreamActive() || panelKeepBusy(kept), nightNow(now)
	if d.awayTick(now, on, busy, false, night) {
		d.mu.Lock()
		on = d.on
		d.mu.Unlock()
	}
	on = d.panelHomeNight(now, on, busy)
	d.idleDimTick(now, on, busy, night)
}
