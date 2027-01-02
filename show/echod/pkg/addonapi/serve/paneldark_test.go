package serve

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Before its page has ever been there, a view asked to show a voice turn has PanelReadyWithin, asked again
// meanwhile; once waited for in vain it has a second like any other, until it has been ready.
func TestAVoiceTurnWaitsForAViewThatIsLoading(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepVoice)
	r.s.PanelKeep("meals", voiceUp)
	first := nextKeep(t, c)
	for range int(addonapi.PanelReadyWithin/time.Second) - 1 {
		r.advance(time.Second)
		if !r.s.PanelKeep("meals", voiceUp) {
			t.Fatal("taken from a view still loading")
		}
	}
	if k := nextKeep(t, c); k.Seq <= first.Seq {
		t.Error("not asked again")
	}
	r.advance(2 * time.Second)
	if r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("waited for without an end")
	}
	if r.s.PanelAwaited("meals") {
		t.Error("still worth waiting for")
	}
	r.s.PanelKeep("meals", nil)
	r.advance(time.Hour)
	r.s.PanelKeep("meals", voiceUp)
	r.advance(addonapi.PanelKeepWithin + time.Millisecond)
	if r.s.PanelKeep("meals", voiceUp) {
		t.Error("the next turn waits for it all over again")
	}

	if err := c.PanelDrawn(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if r.s.addons["meals"].home.dark.slow {
		t.Error("still held slow, its page being there")
	}
}

// A view not up at all is waited for as long, counted from the first that asks; not one that fails.
func TestPanelAwaited(t *testing.T) {
	r, _ := keepRig(t, addonapi.KeepVoice)
	r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted)
	if r.s.PanelAwaited("other") {
		t.Error("another add-on is waited for")
	}
	if !r.s.PanelAwaited("meals") {
		t.Fatal("not waited for")
	}
	r.advance(time.Minute)
	if !r.s.PanelAwaited("meals") {
		t.Fatal("what asks a minute later does not have its own wait")
	}
	for range int(addonapi.PanelReadyWithin/time.Second) + 1 {
		r.advance(time.Second)
		r.s.PanelAwaited("meals")
	}
	if r.s.PanelAwaited("meals") {
		t.Fatal("waited for without an end")
	}
	h := &r.s.addons["meals"].home
	h.dark = homeDarkState{}
	if !r.s.PanelAwaited("meals") {
		t.Fatal("not waited for, all forgotten")
	}
	h.fails = panelGiveUp
	if r.s.PanelAwaited("meals") {
		t.Error("waited for, though it fails each time")
	}
}

// The panel is offered on a dark screen with waits of its own: what comes to nothing there waits longer
// each time, and does not hold back the offer on a lit one.
func TestOffersOnADarkScreenBackOff(t *testing.T) {
	r, _ := keepRig(t)
	r.s.ReleasePanel("meals", addonapi.PanelReasonGesture)
	r.advance(time.Second)
	if r.s.OfferPanel("meals", false) {
		t.Fatal("offered on a lit screen right after a person put it away")
	}
	for i, wait := range []time.Duration{panelHomeRetry, 2 * panelHomeRetry, 4 * panelHomeRetry} {
		if !r.s.OfferPanelDark("meals") {
			t.Fatalf("offer %d: none on a dark screen", i+1)
		}
		r.advance(addonapi.PanelOfferWindow + time.Millisecond) // nobody answers
		for range int(wait/time.Second) - 1 {
			if r.s.OfferPanelDark("meals") {
				t.Fatalf("offered again within %s", wait)
			}
			r.advance(time.Second)
		}
		r.advance(2 * time.Second)
	}
	r.s.homeLeft = false
	if !r.s.OfferPanel("meals", false) {
		t.Error("what failed in the dark holds back the lit screen's offer")
	}
}

func TestPanelDrawnIsTheHomeViews(t *testing.T) {
	r, c := keepRig(t)
	r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted)
	if err := c.PanelDrawn(ctx(t)); code(err) != addonapi.CodeDenied {
		t.Errorf("without the panel: %v", err)
	}
}
