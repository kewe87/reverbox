//go:build !dot

package display

import (
	"testing"
	"time"
)

// resumeTestHost is a homeTestHost with a covered panel that may wait to come back.
type resumeTestHost struct {
	*homeTestHost
	kept string
}

func (h *resumeTestHost) PanelKeptSeat() string { return h.kept }

func (h *resumeTestHost) OfferResume(id string) bool {
	h.note("resume " + id)
	return true
}

func (h *resumeTestHost) WithdrawResumeOffer() { h.note("withdraw-resume") }

// A covered panel that waits is offered back from a free screen, before the home view; a screen that is
// not free takes the offer back, also where no home view is chosen.
func TestPanelResumeBeforeHomeView(t *testing.T) {
	d, home, _ := homeDisplay(t)
	h := &resumeTestHost{homeTestHost: home, kept: "tube"}
	addonHost = func() screenHost { return h }
	frame := func(free bool) string {
		d.panelHomeBegin()
		d.panelHomeOffer(time.Now(), free)
		d.panelHomeSettle()
		return home.said()
	}
	if got := frame(true); got != "resume tube" {
		t.Errorf("a free clock: %q", got)
	}
	if got := frame(false); got != "withdraw; withdraw-resume" {
		t.Errorf("a page over it: %q", got)
	}
	h.kept = ""
	if got := frame(true); got != "offer wall true" {
		t.Errorf("nothing waits: %q", got)
	}
	d.addon.homeTold, d.addon.homeFree = "", false
	d.panelHomeSettle()
	if got := home.said(); got != "withdraw-resume" {
		t.Errorf("without a home view: %q", got)
	}
}
