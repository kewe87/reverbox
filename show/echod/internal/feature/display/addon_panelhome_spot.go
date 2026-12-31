//go:build spot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// The Spot's part of home views (addon_panelhome.go).

// nightTakesScreen is whether the night puts something of its own in the clock's place: the red clock or
// a dark face. A night that only dims the face leaves a home view up, dimmed as the clock is.
func nightTakesScreen() bool { return nightClockOn() || nightDarkOn() }

// panelHomeMenu is whether the menu or the settings are open.
func (d *Display) panelHomeMenu() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.menuOpen || d.sheetOpen
}

// idleDimTick is the Show's: the Spot has no Dim after idle.
func (d *Display) idleDimTick(time.Time, bool, bool, bool) {}

// panelHomeFree is whether a frame's face is the plain clock with nothing over it, as on the Show.
func panelHomeFree(s *roundScene, answerUp, keptNight bool) bool {
	return s.phase == "idle" && s.cue == "" && !s.turnOver && !answerUp &&
		s.call.Phase == phone.Idle && !s.ringing.any() &&
		(keptNight || !s.redClock) && s.sunrise == 0 &&
		!s.menuOpen && !s.sheetOpen && !s.showVolume && !s.btPairing &&
		!s.showCamera && !s.showAlert && !s.showDash && s.addonPage == nil &&
		!s.showVideo && !s.showVideoAsk &&
		!s.setupAsking && !s.firstRunUp && !s.pin.open && s.portal == nil &&
		!s.showNotification && !s.showReminder && !s.showAnnouncement && !s.announceRecording && s.photoHide == nil
}
