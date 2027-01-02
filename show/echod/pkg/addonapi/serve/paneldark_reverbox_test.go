//go:build linux && reverbox

package serve

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// told is the next panel.dark the view is sent.
func (d *darkRig) told(t *testing.T) bool {
	t.Helper()
	for {
		select {
		case ev := <-d.c.Events():
			if ev.Event != addonapi.EventPanelDark {
				continue
			}
			var v addonapi.PanelDark
			if err := ev.Decode(&v); err != nil {
				t.Fatal(err)
			}
			return v.Dark
		case <-time.After(5 * time.Second):
			t.Fatal("no panel.dark")
		}
	}
}

func (d *darkRig) drawn(t *testing.T) {
	t.Helper()
	if err := d.c.PanelDrawn(ctx(t)); err != nil {
		t.Fatal(err)
	}
}

// takeDark has the view offered the panel on a dark screen and take it, its screen out as the display's
// next frame finds it.
func (d *darkRig) takeDark(t *testing.T) {
	t.Helper()
	if !d.r.s.OfferPanelDark("meals") {
		t.Fatal("no offer on a dark screen")
	}
	nextPanel(t, d.ch)
	lease, err := d.c.PanelTakeResumable(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	nextPanel(t, d.ch)
	d.socket = lease.SeatSocket
	if !d.r.s.PausePanel("meals", true) {
		t.Fatal("a view that is only starting could not be told of the dark screen")
	}
	if !d.told(t) {
		t.Fatal("told that the screen is lit")
	}
}

// A view loads on a dark screen with its compositor running, and is stopped as soon as it says that its
// page is there. Lit, it goes on, and its picture is waited for.
func TestAViewLoadsOnADarkScreen(t *testing.T) {
	d := newDarkRig(t, time.Hour)
	d.r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted)
	nextPanel(t, d.ch)
	d.takeDark(t)
	d.compositor(t)
	d.want(t, seatServerEnableSeat)
	d.open(t)

	said := make(chan error, 1)
	go func() { said <- d.c.PanelDrawn(ctx(t)) }()
	select {
	case err := <-said:
		t.Fatalf("panel.drawn answered before the compositor stopped: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	d.stopped(t)
	if err := <-said; err != nil {
		t.Fatal(err)
	}
	if !d.r.s.PanelDark("meals") {
		t.Error("the panel is not held dark")
	}

	d.screen(t, false)
	if d.told(t) {
		t.Error("told that the screen is out")
	}
	if d.r.s.PanelDrawn("meals") {
		t.Error("the picture of before the dark counts as the new one")
	}
	d.drawn(t)
	if !d.r.s.PanelDrawn("meals") {
		t.Error("its picture is still waited for")
	}
}

// A page that says nothing is stopped all the same after a while; one still loading when the screen goes
// out is not stopped at once.
func TestALoadingViewIsStoppedInTheEnd(t *testing.T) {
	d := newDarkRig(t, 150*time.Millisecond)
	d.r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted)
	nextPanel(t, d.ch)
	d.r.s.OfferPanel("meals", true)
	nextPanel(t, d.ch)
	lease, err := d.c.PanelTake(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	d.socket = lease.SeatSocket
	d.compositor(t)
	d.want(t, seatServerEnableSeat)
	d.open(t)
	if !d.r.s.PausePanel("meals", true) {
		t.Fatal("PausePanel(true) = false")
	}
	d.stopped(t)
}

// What ends on a dark screen is offered the panel there again after a wait that grows, however it ended.
func TestEndsOnADarkScreenBackOff(t *testing.T) {
	d := newDarkRig(t, time.Hour)
	d.screen(t, true)
	d.r.s.ReleasePanel("meals", addonapi.PanelReasonStalled)
	eventually(t, "the panel given back", func() bool { return d.r.s.PanelOwner() == "" && !d.r.s.PanelReleasing() })
	if d.r.s.OfferPanelDark("meals") {
		t.Fatal("offered again at once")
	}
	if !d.r.s.OfferPanel("meals", false) {
		t.Fatal("held back on a lit screen")
	}
	d.r.s.WithdrawPanelOffer()
	d.r.advance(panelHomeRetry)
	if !d.r.s.OfferPanelDark("meals") {
		t.Fatal("not offered after the wait")
	}
}

// The home view's compositor is kept over what a person puts over it and over the night, and taken up by
// the next offer; not once it is no longer the home view, and the add-on hears of that.
func TestTheHomeViewComesBackWithItsSeat(t *testing.T) {
	for _, why := range []string{addonapi.PanelReasonGesture, addonapi.PanelReasonNight, addonapi.PanelReasonDevice, addonapi.PanelReasonVoice} {
		t.Run(why, func(t *testing.T) {
			d := newDarkRig(t, time.Hour)
			if _, err := d.c.PanelTakeResumable(ctx(t)); err != nil { // the same lease, now to come back
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { defer close(done); d.r.s.ReleasePanel("meals", why) }()
			d.stopped(t)
			<-done
			if ev := nextPanel(t, d.ch); ev.State.Active || !ev.State.Resume {
				t.Fatalf("%+v, want one that comes back", ev.State)
			}
			if !d.r.s.PanelSeatKept("meals") || d.r.s.PanelKeptSeat() != "" || d.r.s.OfferResume("meals") {
				t.Fatal("not kept, or offered past the home view's own offers")
			}
			d.r.s.OfferPanel("meals", true)
			nextPanel(t, d.ch)
			res := make(chan error, 1)
			go func() { _, err := d.c.PanelTakeResumable(ctx(t)); res <- err }()
			d.want(t, seatServerEnableSeat)
			if err := <-res; err != nil {
				t.Fatal(err)
			}
			nextPanel(t, d.ch)

			done = make(chan struct{})
			go func() { defer close(done); d.r.s.ReleasePanel("meals", why) }()
			d.stopped(t)
			<-done
			nextPanel(t, d.ch)
			d.r.s.SetPanelHome("")
			if ev := nextPanel(t, d.ch); ev.State.Active || ev.State.Resume || ev.State.Reason != addonapi.PanelReasonUnchosen {
				t.Errorf("%+v, want the end of it", ev.State)
			}
			if d.r.s.PanelSeatKept("meals") {
				t.Error("still kept")
			}
		})
	}
}
