package serve

import (
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// keepRig is homeRig with "meals" showing voice turns, alarms and the night itself, and the panel taken
// saying claims.
func keepRig(t *testing.T, claims ...string) (*rig, *addonapi.Client) {
	t.Helper()
	r := newRig(t, func(dir string) Grant {
		g := everything(dir)
		g.Keeps = []string{addonapi.KeepVoice, addonapi.KeepAlarm, addonapi.KeepNight}
		return g
	})
	r.freeze()
	r.s.SetScreen(&sink{})
	r.s.SetPanel(&fakePanel{})
	c := r.dial()
	ch := c.WatchPanel()
	r.s.SetPanelHome("meals")
	if !r.s.OfferPanel("meals", false) {
		t.Fatal("no offer")
	}
	nextPanel(t, ch)
	if _, err := c.PanelTakeKeeping(ctx(t), claims...); err != nil {
		t.Fatalf("panel.take: %v", err)
	}
	nextPanel(t, ch)
	return r, c
}

func nextKeep(t *testing.T, c *addonapi.Client) addonapi.PanelKeep {
	t.Helper()
	for {
		select {
		case ev := <-c.Events():
			if ev.Event != addonapi.EventPanelKeep {
				continue
			}
			var k addonapi.PanelKeep
			if err := ev.Decode(&k); err != nil {
				t.Fatal(err)
			}
			return k
		case <-time.After(5 * time.Second):
			t.Fatal("no panel.keep")
		}
	}
}

var voiceUp = []addonapi.KeptItem{{What: addonapi.KeepVoice}}

// An add-on that answers keeps the screen; one whose page is there and that does not has it for a second,
// and the view has failed.
func TestPanelKeepNeedsTheAnswer(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepVoice)
	if err := c.PanelDrawn(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if got := r.s.PanelClaims("meals"); len(got) != 1 || got[0] != addonapi.KeepVoice {
		t.Fatalf("claims %v", got)
	}
	if !r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("not kept while the answer is awaited")
	}
	k := nextKeep(t, c)
	if k.Seq == 0 || k.WithinMs != 1000 || len(k.Show) != 1 || k.Show[0].What != addonapi.KeepVoice {
		t.Fatalf("%+v", k)
	}
	r.advance(900 * time.Millisecond)
	if !r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("not kept within the second")
	}
	r.advance(200 * time.Millisecond)
	if r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("kept without an answer")
	}
	r.s.mu.Lock()
	fails := r.s.addons["meals"].home.fails
	r.s.mu.Unlock()
	if fails != 1 {
		t.Errorf("counted %d failures", fails)
	}
}

// Answered, it is kept for as long as the add-on goes on answering: asked again every few seconds, and
// one that has hung is found out.
func TestPanelKeepFindsAHungView(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepVoice)
	r.s.PanelKeep("meals", voiceUp)
	if err := c.PanelKept(ctx(t), nextKeep(t, c).Seq); err != nil {
		t.Fatal(err)
	}
	r.advance(addonapi.PanelKeepAskAgain - time.Second)
	if !r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("not kept after the answer")
	}
	r.advance(time.Second)
	if !r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("not kept as it is asked again")
	}
	nextKeep(t, c) // and not answered
	r.advance(addonapi.PanelKeepWithin + time.Millisecond)
	if r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("a hung view keeps the screen")
	}
}

// A view that just got the panel may still be loading its page: the night waits for its first answer, asked again
// meanwhile, and one that never answers has failed once that time is over.
func TestPanelKeepGivesAFreshViewTimeForTheNight(t *testing.T) {
	night := []addonapi.KeptItem{{What: addonapi.KeepNight}}
	failures := func(r *rig) int {
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		return r.s.addons["meals"].home.fails
	}

	t.Run("answers once its page is there", func(t *testing.T) {
		r, c := keepRig(t, addonapi.KeepNight)
		r.s.PanelKeep("meals", night)
		first := nextKeep(t, c)
		r.advance(3 * time.Second)
		if !r.s.PanelKeep("meals", night) {
			t.Fatal("the night was taken from a view still loading")
		}
		again := nextKeep(t, c)
		if again.Seq <= first.Seq {
			t.Fatalf("not asked again: %d after %d", again.Seq, first.Seq)
		}
		if err := c.PanelKept(ctx(t), again.Seq); err != nil {
			t.Fatal(err)
		}
		r.advance(2 * time.Second)
		if !r.s.PanelKeep("meals", night) || failures(r) != 0 {
			t.Fatalf("not kept after the answer, %d failures", failures(r))
		}
	})

	t.Run("never answers", func(t *testing.T) {
		r, _ := keepRig(t, addonapi.KeepNight)
		r.s.PanelKeep("meals", night)
		r.advance(panelKeepLoading - time.Second)
		if !r.s.PanelKeep("meals", night) || failures(r) != 0 {
			t.Fatal("given up before its time")
		}
		r.advance(3 * time.Second)
		if r.s.PanelKeep("meals", night) || failures(r) != 1 {
			t.Fatalf("still kept, or not counted: %d failures", failures(r))
		}
	})

	t.Run("something else comes up", func(t *testing.T) {
		r, _ := keepRig(t, addonapi.KeepNight, addonapi.KeepAlarm)
		r.s.PanelKeep("meals", night)
		r.advance(3 * time.Second)
		if r.s.PanelKeep("meals", append([]addonapi.KeptItem{{What: addonapi.KeepAlarm}}, night...)) {
			t.Fatal("an alarm waits on a view that is not there")
		}
		if failures(r) != 0 {
			t.Errorf("counted %d failures", failures(r))
		}
	})
}

// Nothing up is said once, with nothing to answer.
func TestPanelKeepSaysWhenItIsOver(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepVoice)
	if r.s.PanelKeep("meals", nil) {
		t.Fatal("kept over nothing")
	}
	r.s.PanelKeep("meals", voiceUp)
	first := nextKeep(t, c)
	if err := c.PanelKept(ctx(t), first.Seq); err != nil {
		t.Fatal(err)
	}
	r.s.PanelKeep("meals", nil)
	over := nextKeep(t, c)
	if over.Seq != first.Seq+1 || over.WithinMs != 0 || over.Show == nil || len(over.Show) != 0 {
		t.Fatalf("%+v", over)
	}
	r.advance(time.Hour)
	if r.s.PanelKeep("meals", nil) {
		t.Fatal("kept over nothing")
	}
}

// A claim is some of addon.json's "keeps", and only the chosen home view with the panel keeps anything.
func TestPanelKeepClaims(t *testing.T) {
	r, c := keepRig(t)
	if got := r.s.PanelClaims("meals"); len(got) != 0 {
		t.Fatalf("a plain take claims %v", got)
	}
	if _, err := c.PanelTakeKeeping(ctx(t), addonapi.KeepTimer); code(err) != addonapi.CodeDenied {
		t.Fatalf("a claim addon.json does not list: %v", err)
	}
	if _, err := c.PanelTakeKeeping(ctx(t), addonapi.KeepAlarm); err != nil {
		t.Fatalf("taking it again: %v", err)
	}
	if got := r.s.PanelClaims("meals"); len(got) != 1 {
		t.Fatalf("claims %v", got)
	}
	r.s.SetPanelHome("")
	if r.s.PanelClaims("meals") != nil || r.s.PanelKeep("meals", voiceUp) {
		t.Fatal("kept by one that is not the home screen")
	}
}

func TestValidKeeps(t *testing.T) {
	keep := []string{addonapi.CapPanelKeep}
	for _, tc := range []struct {
		caps, keeps []string
		want        string
	}{
		{nil, nil, ""},
		{keep, []string{addonapi.KeepTimer, addonapi.KeepNight}, ""},
		{keep, nil, `needs "keeps"`},
		{nil, []string{addonapi.KeepTimer}, "is for an add-on"},
		{keep, []string{"volume"}, "is not one of"},
		{keep, []string{addonapi.KeepTimer, addonapi.KeepTimer}, "twice"},
		{keep, []string{addonapi.KeepVoice}, "needs voice.events"},
	} {
		err := addonapi.ValidKeeps(tc.caps, tc.keeps)
		if (tc.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ValidKeeps(%v, %v) = %v, want %q", tc.caps, tc.keeps, err, tc.want)
		}
	}
}
