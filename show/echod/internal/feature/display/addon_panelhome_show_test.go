//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

// The clock is free with music playing or photos up, and not with a page, a menu, a prompt or the night
// over it.
func TestPanelHomeFree(t *testing.T) {
	idle := func() *scene { return &scene{phase: "idle", call: phone.State{Phase: phone.Idle}} }
	s := idle()
	s.nowPlaying, s.strip = true, true
	if !panelHomeFree(idle(), false, false) || !panelHomeFree(s, false, false) {
		t.Error("the plain clock, or music on it, is not free")
	}
	if panelHomeFree(idle(), true, false) {
		t.Error("free with an answer up")
	}
	for name, over := range map[string]func(s *scene){
		"a turn":           func(s *scene) { s.phase = "listening" },
		"an answer":        func(s *scene) { s.phase = "lingering" },
		"a call":           func(s *scene) { s.call.Phase = phone.Ringing },
		"the settings":     func(s *scene) { s.showSheet = true },
		"the drawer":       func(s *scene) { s.showDrawer = true },
		"a camera":         func(s *scene) { s.showCamera = true },
		"the forecast":     func(s *scene) { s.showWeather = true },
		"the calendar":     func(s *scene) { s.showCalendar = true },
		"an alert":         func(s *scene) { s.showAlert = true },
		"the dashboard":    func(s *scene) { s.showDash = true },
		"a cast":           func(s *scene) { s.showCast = true },
		"the deck":         func(s *scene) { s.showDeck = true },
		"an add-on's page": func(s *scene) { s.addonPage = &addonPageView{} },
		"a video":          func(s *scene) { s.showVideo = true },
		"a prompt":         func(s *scene) { s.setupAsking = true },
		"the PIN pad":      func(s *scene) { s.pin.open = true },
		"a notification":   func(s *scene) { s.showNotification = true },
		"a reminder":       func(s *scene) { s.showReminder = true },
		"an announcement":  func(s *scene) { s.showAnnouncement = true },
		"an event":         func(s *scene) { s.popup = &hass.Event{} },
		"the wake light":   func(s *scene) { s.sunrise = 0.5 },
		"the night clock":  func(s *scene) { s.redClock = true },
		"the night light":  func(s *scene) { s.nightDim = true },
	} {
		s := idle()
		over(s)
		if panelHomeFree(s, false, false) {
			t.Errorf("free under %s", name)
		}
	}
}

// Whatever of the Show's own is opened takes the panel from a home view, and keeps it from being offered.
func TestPanelHomeGivesWayToPages(t *testing.T) {
	d, h, _ := homeDisplay(t)
	soon := time.Now().Add(time.Minute)
	for name, page := range map[string]func(up bool){
		"the settings": func(up bool) { d.sheet = up },
		"the drawer":   func(up bool) { d.drawer = up },
		"the Wi-Fi":    func(up bool) { d.wifiOpen = up },
		"the deck":     func(up bool) { d.deckUp = up },
		"a dashboard":  func(up bool) { d.dash = up },
		"an event": func(up bool) {
			if d.popup = nil; up {
				d.popup = &hass.Event{}
			}
		},
		"the forecast": func(up bool) {
			if d.weatherUntil = (time.Time{}); up {
				d.weatherUntil = soon
			}
		},
		"the calendar": func(up bool) {
			if d.calUntil = (time.Time{}); up {
				d.calUntil = soon
			}
		},
	} {
		d.up(h, "wall")
		page(true)
		if d.panelFrame(time.Now(), "idle", false) || h.said() != "release-panel wall preempted" {
			t.Errorf("%s is not seen", name)
		}
		d.panelHomeOffer(time.Now(), true)
		if got := h.said(); got != "" {
			t.Errorf("under %s: %q", name, got)
		}
		page(false)
	}
	d.panelHomeOffer(time.Now(), true)
	if got := h.said(); got != "offer wall true" {
		t.Errorf("after them: %q", got)
	}
}

// The screen dims under a home view as under the clock, and not under an add-on opened by hand.
func TestPanelHomeDims(t *testing.T) {
	d, h, _ := homeDisplay(t)
	if err := config.Set().Screen().DimAfterMinutes(5); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for owner, want := range map[string]bool{"wall": true, "game": false} {
		d.idleDimmed, d.usedAt = false, time.Time{}
		d.up(h, owner)
		d.panelFrame(start, "idle", false)
		d.panelFrame(start.Add(2*time.Hour), "idle", false)
		if d.idleDimmed != want {
			t.Errorf("%s: dimmed %v, want %v", owner, d.idleDimmed, want)
		}
	}
}
