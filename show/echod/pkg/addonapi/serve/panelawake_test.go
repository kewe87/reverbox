package serve

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The home view keeps the screen awake for as long as it goes on saying so, and lapses 150 s after it
// last did.
func TestPanelAwakeLapsesUnrepeated(t *testing.T) {
	r, c := keepRig(t)
	if r.s.PanelAwake() {
		t.Fatal("awake before anything was asked")
	}
	if err := c.PanelAwake(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		r.advance(time.Minute)
		if err := c.PanelAwake(ctx(t), true); err != nil {
			t.Fatal(err)
		}
	}
	r.advance(addonapi.PanelAwakeFor - time.Second)
	if !r.s.PanelAwake() {
		t.Fatal("lapsed within its time")
	}
	r.advance(time.Second)
	if r.s.PanelAwake() {
		t.Fatal("still awake 150 s after the last panel.awake")
	}
}

func TestPanelAwakeGivenUp(t *testing.T) {
	r, c := keepRig(t)
	for _, on := range []bool{true, false, false} {
		if err := c.PanelAwake(ctx(t), on); err != nil {
			t.Fatal(err)
		}
		if r.s.PanelAwake() != on {
			t.Fatalf("after on %v: awake %v", on, r.s.PanelAwake())
		}
	}
}

// It goes with the panel, however that is lost, and a panel taken again starts without it.
func TestPanelAwakeEndsWithThePanel(t *testing.T) {
	for name, end := range map[string]func(*rig, *addonapi.Client){
		"taken back by the device":  func(r *rig, _ *addonapi.Client) { r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted) },
		"given back by the add-on":  func(_ *rig, c *addonapi.Client) { c.PanelRelease(ctx(t)) },
		"no longer the home screen": func(r *rig, _ *addonapi.Client) { r.s.SetPanelHome("") },
		"the add-on gone":           func(_ *rig, c *addonapi.Client) { c.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			r, c := keepRig(t)
			if err := c.PanelAwake(ctx(t), true); err != nil {
				t.Fatal(err)
			}
			end(r, c)
			deadline := time.Now().Add(5 * time.Second)
			for r.s.PanelAwake() {
				if time.Now().After(deadline) {
					t.Fatal("still awake without the panel")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
	t.Run("taken again", func(t *testing.T) {
		r, c := keepRig(t)
		ch := c.WatchPanel()
		if err := c.PanelAwake(ctx(t), true); err != nil {
			t.Fatal(err)
		}
		r.s.ReleasePanel("meals", addonapi.PanelReasonPreempted)
		nextPanel(t, ch)
		if err := c.PanelAwake(ctx(t), true); addonapi.CodeOf(err) != addonapi.CodeDenied {
			t.Fatalf("panel.awake without the panel: %v", err)
		}
		if !r.s.OfferPanel("meals", true) {
			t.Fatal("no offer")
		}
		nextPanel(t, ch)
		if _, err := c.PanelTake(ctx(t)); err != nil {
			t.Fatal(err)
		}
		if r.s.PanelAwake() {
			t.Fatal("the new panel came awake")
		}
	})
}

// Only the home view: an add-on with the panel that somebody opened by hand is refused, and so is one
// without the capability.
func TestPanelAwakeIsTheHomeViewsAlone(t *testing.T) {
	t.Run("has the panel, not the home screen", func(t *testing.T) {
		r, c := keepRig(t)
		r.s.mu.Lock()
		r.s.homeChosen = "another"
		r.s.mu.Unlock()
		if err := c.PanelAwake(ctx(t), true); addonapi.CodeOf(err) != addonapi.CodeDenied {
			t.Fatalf("panel.awake: %v", err)
		}
		if r.s.PanelAwake() {
			t.Fatal("awake")
		}
	})
	t.Run("without the capability", func(t *testing.T) {
		r := newRig(t, func(dir string) Grant {
			g := everything(dir)
			g.Caps = []string{addonapi.CapScreen, addonapi.CapPanel, addonapi.CapPanelHome}
			return g
		})
		c := r.dial()
		if err := c.PanelAwake(ctx(t), true); addonapi.CodeOf(err) != addonapi.CodeDenied {
			t.Fatalf("panel.awake: %v", err)
		}
	})
}
