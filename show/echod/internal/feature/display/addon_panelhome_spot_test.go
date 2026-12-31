//go:build spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// As on the Show: the face is free with music playing, and not with anything over it.
func TestPanelHomeFreeSpot(t *testing.T) {
	idle := func() *roundScene { return &roundScene{phase: "idle", call: phone.State{Phase: phone.Idle}} }
	s := idle()
	s.nowPlaying = true
	if !panelHomeFree(idle(), false, false) || !panelHomeFree(s, false, false) || panelHomeFree(idle(), true, false) {
		t.Error("the plain clock, or music on it, is not free, or it is with an answer up")
	}
	for name, over := range map[string]func(s *roundScene){
		"a turn":          func(s *roundScene) { s.phase = "listening" },
		"a call":          func(s *roundScene) { s.call.Phase = phone.Ringing },
		"the menu":        func(s *roundScene) { s.menuOpen = true },
		"the settings":    func(s *roundScene) { s.sheetOpen = true },
		"a camera":        func(s *roundScene) { s.showCamera = true },
		"the dashboard":   func(s *roundScene) { s.showDash = true },
		"a notification":  func(s *roundScene) { s.showNotification = true },
		"a reminder":      func(s *roundScene) { s.showReminder = true },
		"an announcement": func(s *roundScene) { s.showAnnouncement = true },
		"the wake light":  func(s *roundScene) { s.sunrise = 0.5 },
		"the night clock": func(s *roundScene) { s.redClock = true },
	} {
		s := idle()
		over(s)
		if panelHomeFree(s, false, false) {
			t.Errorf("free under %s", name)
		}
	}
}

// The menu takes the panel from a home view; a night that only dims the face does not.
func TestPanelHomeGivesWaySpot(t *testing.T) {
	d, h, _ := homeDisplay(t)
	nightNowOn(t, true)
	if err := config.Set().Screen().AtNightDark(false, false, false); err != nil {
		t.Fatal(err)
	}
	d.up(h, "wall")
	if !d.panelFrame(time.Now(), "idle", false) {
		t.Fatalf("a dimmed night took the panel: %q", h.said())
	}
	d.menuOpen = true
	if d.panelFrame(time.Now(), "idle", false) || h.said() != "release-panel wall preempted" {
		t.Error("the menu is not seen")
	}
}
