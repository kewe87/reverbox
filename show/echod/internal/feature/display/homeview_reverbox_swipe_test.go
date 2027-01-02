//go:build reverbox && !dot && !spot && !panel

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The swipe from the top edge and the way back to the browser view (homeview_reverbox.go).

func (r *keepRig) swipeTop() {
	r.d.panelContact(touch.Contact{Phase: touch.ContactDown, X: 400, Y: 5})
	r.d.panelContact(touch.Contact{Phase: touch.ContactMove, X: 400, Y: 200})
	r.d.panelContact(touch.Contact{Phase: touch.ContactUp, X: 400, Y: 200})
	r.d.panelFingerUp()
}

// clockFrame is a frame of the clock's with nothing over it but what the device itself has open.
func (r *keepRig) clockFrame() {
	r.frame("idle")
	r.d.panelHomeOffer(time.Now(), true)
}

// untouchedFor is the last touch having been that long ago.
func (r *keepRig) untouchedFor(by time.Duration) {
	r.d.mu.Lock()
	r.d.touchedAt = time.Now().Add(-by)
	r.d.mu.Unlock()
}

// offerSeen waits for the next offer and leaves it unanswered.
func (r *keepRig) offerSeen(panels <-chan addonapi.PanelEvent) {
	r.t.Helper()
	for end := time.After(5 * time.Second); ; {
		select {
		case ev := <-panels:
			if ev.Event == addonapi.EventPanelOffer {
				return
			}
		case <-end:
			r.t.Fatal("no offer")
		}
	}
}

func TestSwipeFromTheViewOpensTheSettings(t *testing.T) {
	r := keepDisplay(t)
	r.swipeTop()
	if r.srv.PanelOwner() != "" {
		t.Fatal("the view still has the screen")
	}
	if !r.d.sheetUp() {
		t.Fatal("the settings are not open after one swipe")
	}
	r.clockFrame()
	r.noOffer()
}

// otherHome is a host where what has the panel is not the home view.
type otherHome struct{ screenHost }

func (otherHome) PanelHome() string { return "" }

func TestSwipeFromAnotherAddonOnlyEndsIt(t *testing.T) {
	r := keepDisplay(t)
	host := addonHost()
	addonHost = func() screenHost { return otherHome{host} }
	r.swipeTop()
	if r.srv.PanelOwner() != "" || r.d.sheetUp() || r.d.addon.panel.home.back.Load() {
		t.Fatal("more than the add-on ended")
	}
}

func TestViewIsBackOnceTheSettingsClose(t *testing.T) {
	for name, closeIt := range map[string]func(d *Display){
		"closed": func(d *Display) { d.closeSheet() },
		"left alone": func(d *Display) {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.sheetIdleLocked(time.Now())
			d.sheetIdleLocked(time.Now().Add(sheetIdle + time.Second))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := keepDisplay(t)
			r.swipeTop()
			closeIt(r.d)
			if r.d.sheetUp() {
				t.Fatal("still open")
			}
			r.clockFrame()
			r.offered()
			r.frame("idle")
			if r.d.addon.panel.home.back.Load() {
				t.Fatal("the wish outlived the view coming back")
			}
		})
	}
}

func TestViewWaitsForAPageOpenedFromTheSettings(t *testing.T) {
	r := keepDisplay(t)
	r.swipeTop()
	r.d.mu.Lock()
	r.d.wifiOpen = true
	r.d.mu.Unlock()
	r.d.closeSheet()
	r.clockFrame()
	r.noOffer()
	r.d.mu.Lock()
	r.d.wifiOpen = false
	r.d.mu.Unlock()
	r.clockFrame()
	r.offered()
}

func TestViewIsBackSoonAfterTheLastTouch(t *testing.T) {
	for _, c := range []struct {
		name        string
		set         int
		early, late time.Duration
	}{
		{"default", 0, 5 * time.Second, 14 * time.Second},
		{"never to the clock", -1, 5 * time.Second, 14 * time.Second},
		{"the owner's own time", 600, 30 * time.Second, 601 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := keepDisplay(t)
			if err := config.Set().Dashboard().ReturnAfter(c.set); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = config.Set().Dashboard().ReturnAfter(0) })
			r.srv.ReleasePanel("wall", addonapi.PanelReasonGesture)
			r.untouchedFor(c.early)
			r.clockFrame()
			r.noOffer()
			r.untouchedFor(c.late)
			r.clockFrame()
			r.offered()
		})
	}
}

func TestStartBringsTheViewAtOnce(t *testing.T) {
	for _, cmd := range []string{"start", "open"} {
		t.Run(cmd, func(t *testing.T) {
			r := keepDisplay(t)
			r.srv.ReleasePanel("wall", addonapi.PanelReasonGesture)
			r.d.showSheet(true)
			addonHost().(*addonhost.Host).PressCommand("wall", cmd)
			r.clockFrame()
			if r.d.sheetUp() {
				t.Fatal("the settings stayed over it")
			}
			r.offered()
		})
	}
}

func TestTheWayBackLightsNothing(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	r.swipeTop()
	r.d.closeSheet()
	r.off()
	addonHost().(*addonhost.Host).PressCommand("wall", "start")
	r.clockFrame()
	r.noOffer()
	if r.d.lit() {
		t.Fatal("lit the screen")
	}
}

// A view that does not answer the offer is not offered the panel again at once.
func TestAHangingViewIsNotOfferedInALoop(t *testing.T) {
	r := keepDisplay(t)
	r.swipeTop()
	r.d.closeSheet()
	panels := r.c.WatchPanel()
	r.clockFrame()
	r.offerSeen(panels)
	for _, by := range []time.Duration{time.Second, addonapi.PanelOfferWindow} {
		r.advance(by)
		r.clockFrame()
		r.noOffer()
	}
	r.swipeTop() // the screen is still the device's: nothing to swipe away
	r.advance(11 * time.Second)
	r.clockFrame()
	r.offerSeen(panels)
}
