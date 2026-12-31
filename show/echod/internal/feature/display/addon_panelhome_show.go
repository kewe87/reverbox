//go:build !dot && !spot

package display

import (
	"github.com/HuskerMinion/techo5/echod/internal/feature/cast"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// The Show's part of home views (addon_panelhome.go).

// nightTakesScreen is whether the night puts something of its own in the clock's place: always here, the
// night light or a dark screen.
func nightTakesScreen() bool { return true }

// panelHomeMenu is whether a menu or a page of the Show's own is open.
func (d *Display) panelHomeMenu() bool {
	if f := cast.Get(); f.Active() || f.Asking() != "" || f.PairingShown() {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sheet || d.drawer || d.appsPop || d.wifiOpen || d.camtest != nil || d.qrscan != nil || d.popup != nil ||
		d.deckUp || d.customs.up != ""
}

// panelHomeFree is whether a frame's page is the plain clock with nothing over it. What plays is no
// reason to keep a home view away, as it is none to take the panel back from one, and nor is the
// screensaver, which stands in for the clock. keptNight is a view that shows the night itself.
func panelHomeFree(s *scene, answerUp, keptNight bool) bool {
	return s.phase == "idle" && s.cue == "" && !s.turnOver && !answerUp &&
		s.call.Phase == phone.Idle && !s.ring.any() &&
		(keptNight || !s.redClock && !s.nightDim) && s.sunrise == 0 &&
		!s.showSheet && !s.showDrawer && !s.appsPop && !s.showWifi && !s.bt.Pairing &&
		!s.showCamera && !s.showWeather && !s.showRadar && !s.showCalendar && !s.showAlert &&
		!s.showDash && !s.showCast && !s.showDeck && s.custom.name == "" && s.addonPage == nil &&
		!s.showVideo && !s.showVideoAsk && !s.showCastAsk &&
		!s.setupAsking && !s.pin.open && s.portal == nil && s.camtest == nil && s.qrscan == nil &&
		!s.showNotification && !s.showReminder && s.popup == nil && !s.showAnnouncement && !s.announceRecording &&
		!s.updateActive && !s.showVolume && !s.volSlider.open && s.photoHide == nil
}
