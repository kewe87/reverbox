package serve

import (
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// homeRig is a rig with a panel, "meals" chosen as the home screen and connected.
func homeRig(t *testing.T) (*rig, *fakePanel, *addonapi.Client, <-chan addonapi.PanelEvent) {
	t.Helper()
	r := newRig(t, everything)
	r.freeze()
	p := &fakePanel{}
	r.s.SetScreen(&sink{})
	r.s.SetPanel(p)
	c := r.dial()
	ch := c.WatchPanel()
	r.s.SetPanelHome("meals")
	return r, p, c, ch
}

func nextPanel(t *testing.T, ch <-chan addonapi.PanelEvent) addonapi.PanelEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("the connection ended")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no panel event")
	}
	return addonapi.PanelEvent{}
}

// offerTake has the add-on offered the panel and answer it.
func offerTake(t *testing.T, r *rig, c *addonapi.Client, ch <-chan addonapi.PanelEvent) {
	t.Helper()
	if !r.s.OfferPanel("meals", false) {
		t.Fatal("no offer")
	}
	if ev := nextPanel(t, ch); ev.Event != addonapi.EventPanelOffer || ev.Offer.WithinMs != int(addonapi.PanelOfferWindow.Milliseconds()) {
		t.Fatalf("the event is %+v, not the offer", ev)
	}
	if _, err := c.PanelTake(ctx(t)); err != nil {
		t.Fatalf("the offered take: %v", err)
	}
	if ev := nextPanel(t, ch); !ev.State.Active {
		t.Fatalf("the event is %+v, not the panel taken", ev)
	}
}

// Without the owner's choice nothing is offered, and no panel.take goes without a person; with it, one
// take goes for each offer and none after its window.
func TestPanelHomeTakesOnlyOnAnOffer(t *testing.T) {
	r, p, c, ch := homeRig(t)
	refused := func(when string) {
		t.Helper()
		if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
			t.Fatalf("%s: panel.take = %v, want busy", when, err)
		}
	}
	r.s.SetPanelHome("")
	if r.s.OfferPanel("meals", true) {
		t.Fatal("offered without having been chosen")
	}
	refused("not chosen")
	r.s.SetPanelHome("meals")
	refused("chosen, not offered")

	offerTake(t, r, c, ch)
	if r.s.PanelHome() != "meals" {
		t.Fatalf("PanelHome = %q", r.s.PanelHome())
	}
	if awake, _ := r.d.awakeNow(); awake {
		t.Error("a home view keeps the screen awake")
	}
	r.s.ReleasePanel("meals", addonapi.PanelReasonVoice)
	if ev := nextPanel(t, ch); ev.State.Active || ev.State.Reason != addonapi.PanelReasonVoice {
		t.Fatalf("%+v", ev)
	}
	refused("the offer used up")

	if !r.s.OfferPanel("meals", false) {
		t.Fatal("no new offer after a turn")
	}
	r.advance(addonapi.PanelOfferWindow + time.Second)
	refused("the window over")
	if n := len(p.takes); n != 1 {
		t.Errorf("the panel was taken %d times", n)
	}
}

// An add-on without panel.home is not offered the panel, chosen or not.
func TestPanelHomeNeedsTheCapability(t *testing.T) {
	r := newRig(t, func(dir string) Grant {
		g := everything(dir)
		g.Caps = slices.DeleteFunc(slices.Clone(g.Caps), func(c string) bool { return c == addonapi.CapPanelHome })
		return g
	})
	r.s.SetScreen(&sink{})
	r.s.SetPanel(NopPanel{})
	c := r.dial()
	r.s.SetPanelHome("meals")
	if r.s.OfferPanel("meals", true) {
		t.Fatal("offered without panel.home")
	}
	if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
		t.Fatalf("panel.take = %v, want busy", err)
	}
}

// After each thing the device took the screen for, there is one offer, however often the display asks.
func TestPanelHomeOfferedOnceAfterEach(t *testing.T) {
	r, _, c, ch := homeRig(t)
	for _, why := range []string{addonapi.PanelReasonVoice, addonapi.PanelReasonPreempted, addonapi.PanelReasonNight} {
		offerTake(t, r, c, ch)
		if r.s.OfferPanel("meals", true) {
			t.Fatal("offered while it has the panel")
		}
		r.s.ReleasePanel("meals", why)
		if ev := nextPanel(t, ch); ev.State.Active || ev.State.Reason != why {
			t.Fatalf("%s: %+v", why, ev)
		}
		if !r.s.OfferPanel("meals", false) {
			t.Fatalf("%s: no offer after it", why)
		}
		for range 5 {
			if r.s.OfferPanel("meals", false) {
				t.Fatalf("%s: offered twice", why)
			}
		}
		if ev := nextPanel(t, ch); ev.Event != addonapi.EventPanelOffer {
			t.Fatalf("%s: %+v", why, ev)
		}
		r.s.WithdrawPanelOffer()
		if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
			t.Fatalf("%s: a take on a withdrawn offer = %v", why, err)
		}
	}
	// A turn under way is somebody's: nothing is offered into it.
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceListening})
	if r.s.OfferPanel("meals", true) {
		t.Error("offered during a turn")
	}
}

// A view a person put away waits until the screen has been left alone.
func TestPanelHomeWaitsAfterAPerson(t *testing.T) {
	r, _, c, ch := homeRig(t)
	for _, why := range []string{addonapi.PanelReasonGesture, addonapi.PanelReasonButtons, addonapi.PanelReasonDevice} {
		offerTake(t, r, c, ch)
		r.s.ReleasePanel("meals", why)
		nextPanel(t, ch)
		if r.s.OfferPanel("meals", false) {
			t.Fatalf("%s: offered at once", why)
		}
		if !r.s.OfferPanel("meals", true) {
			t.Fatalf("%s: not offered once the screen was left alone", why)
		}
		nextPanel(t, ch)
		r.s.WithdrawPanelOffer()
	}
}

// offerWaits lets n offers go unanswered and says how long each was waited for; the first is counted
// from now, each other from when the one before had lapsed.
func offerWaits(t *testing.T, r *rig, ch <-chan addonapi.PanelEvent, n int) []time.Duration {
	t.Helper()
	var waits []time.Duration
	for i := range n {
		var waited time.Duration
		for !r.s.OfferPanel("meals", true) {
			r.advance(time.Second)
			if waited += time.Second; waited > time.Hour {
				t.Fatalf("no offer number %d", i+1)
			}
		}
		waits = append(waits, waited)
		nextPanel(t, ch) // the offer, left unanswered
		r.advance(addonapi.PanelOfferWindow + time.Second)
	}
	return waits
}

// Offers that come to nothing are made further and further apart, up to ten minutes, and never stop: a
// view that recovers is back without the device being started anew.
func TestPanelHomeRetriesFurtherApart(t *testing.T) {
	r, _, c, ch := homeRig(t)
	s := time.Second
	want := []time.Duration{0, 10 * s, 20 * s, 40 * s, 80 * s, 160 * s, 320 * s, 600 * s, 600 * s, 600 * s}
	if got := offerWaits(t, r, ch, len(want)); !slices.Equal(got, want) {
		t.Errorf("waited %v before the offers, want %v", got, want)
	}
	// A view that answers at last gets the panel, and ten quiet minutes after the wait forget the failures.
	if r.s.OfferPanel("meals", true) { // the last offer's lapse is counted here
		t.Fatal("offered without a wait")
	}
	r.advance(panelHomeRetryMost)
	offerTake(t, r, c, ch)
	r.advance(panelHomeForget)
	r.s.ReleasePanel("meals", addonapi.PanelReasonStalled)
	nextPanel(t, ch)
	if got := offerWaits(t, r, ch, 2); !slices.Equal(got, []time.Duration{10 * s, 20 * s}) {
		t.Errorf("waited %v after ten good minutes, want the waits from the start", got)
	}
}

// A view that dies with the panel each time it gets it is offered it ever more rarely: over hours, no more
// than once in ten minutes.
func TestPanelHomeCrashLoopSlowsDown(t *testing.T) {
	r, p, c, ch := homeRig(t)
	took := 0
	// 5000 s: the waits up to 320 s take some 700 s, and each ten minutes after that brings one more.
	for range 1000 {
		if r.s.OfferPanel("meals", true) {
			nextPanel(t, ch)
			if _, err := c.PanelTake(ctx(t)); err != nil {
				t.Fatal(err)
			}
			took++
			_ = c.Close() // the process died; its supervisor starts it again
			eventually(t, "the panel given back", func() bool { return r.s.PanelOwner() == "" && !r.s.PanelReleasing() })
			c = r.dial()
			ch = c.WatchPanel()
		}
		r.advance(5 * time.Second)
	}
	if took < 8 || took > 15 {
		t.Errorf("the panel was given %d times in 5000 s, want 8 to 15", took)
	}
	if len(p.releases) != took {
		t.Errorf("taken %d times and given back %d times", took, len(p.releases))
	}
}

// A device too busy for an answered offer is no failure of the add-on's.
func TestPanelHomeBusyIsNoFailure(t *testing.T) {
	r, p, c, ch := homeRig(t)
	p.takeErr = addonapi.Errorf(addonapi.CodeBusy, "the screen is busy")
	for range 15 {
		if !r.s.OfferPanel("meals", false) {
			t.Fatal("no offer")
		}
		nextPanel(t, ch)
		if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
			t.Fatal(err)
		}
		r.advance(panelHomeBusyWait)
	}
}

// Something else chosen takes the panel back at once, and an offer still open with it.
func TestPanelHomeUnchosenAtOnce(t *testing.T) {
	r, _, c, ch := homeRig(t)
	offerTake(t, r, c, ch)
	r.s.SetPanelHome("")
	if r.s.PanelOwner() != "" {
		t.Fatal("it kept the panel")
	}
	if ev := nextPanel(t, ch); ev.State.Active || ev.State.Reason != addonapi.PanelReasonUnchosen {
		t.Fatalf("%+v", ev)
	}
	r.s.SetPanelHome("meals")
	if !r.s.OfferPanel("meals", false) {
		t.Fatal("not offered when chosen again")
	}
	r.s.SetPanelHome("")
	if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
		t.Fatalf("a take on the offer from before = %v", err)
	}
}

// Another add-on a person opens takes the panel from the home view, as it would from the clock, and the
// home view is offered it again when that one ends; one opened by hand is not displaced so.
func TestPanelHomeYieldsToAnotherAddon(t *testing.T) {
	r, _, c, ch := homeRig(t)
	g := everything(r.dir)
	g.ID = "game"
	path, err := r.s.Open(g)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.s.Close("game") })
	game, err := addonapi.Dial(ctx(t), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { game.Close() })

	offerTake(t, r, c, ch)
	if _, err := game.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
		t.Fatalf("a take nobody asked for = %v", err)
	}
	if r.s.PanelOwner() != "meals" {
		t.Fatal("a take nobody asked for displaced the home view")
	}
	r.s.Asked("game")
	if _, err := game.PanelTake(ctx(t)); err != nil {
		t.Fatalf("the game's take: %v", err)
	}
	if ev := nextPanel(t, ch); ev.State.Active || ev.State.Reason != addonapi.PanelReasonPreempted {
		t.Fatalf("%+v", ev)
	}
	if r.s.OfferPanel("meals", true) {
		t.Error("offered while the game has the panel")
	}
	if awake, _ := r.d.awakeNow(); !awake {
		t.Error("the game does not keep the screen awake")
	}
	r.s.Asked("meals")
	if _, err := c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
		t.Errorf("the home view displaced the game: %v", err)
	}
	r.advance(addonapi.ScreenOpenWindow + time.Second)
	r.s.ReleasePanel("game", addonapi.PanelReasonGesture)
	if !r.s.OfferPanel("meals", false) {
		t.Error("not offered once the game was left")
	}
}
