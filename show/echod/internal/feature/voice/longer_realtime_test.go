//go:build !reverbox

package voice

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/realtime"
)

// The tests of longer listening that need realtime voice, here so that longer_test.go builds without it.

// In realtime voice an add-on's quick answer asks for it, a late one does not, and the session's own end
// is known.
func TestLongerListeningInRealtime(t *testing.T) {
	g := newRTRig(t)
	g.gate.addon = func(ctx context.Context) (string, bool) {
		AskLonger(ctx, Longer{Addon: "Cam", For: 20 * time.Second})
		return "Step 2.", false
	}
	if g.r.remaining() != 0 {
		t.Error("time left with no session")
	}
	_ = g.r.Start("")
	s := g.waitDial(t)
	s.events <- realtime.Event{Kind: realtime.Call, CallID: "c", Name: "addon_cam_look", Args: `{}`}
	for _, e := range g.waitPosted(t, evLonger) {
		if e.kind == evLonger && (e.longer == nil || e.longer.Addon != "Cam" || e.longer.For != 20*time.Second) {
			t.Errorf("asked %+v", e.longer)
		}
	}
	if left := g.r.remaining(); left <= 4*time.Minute || left > realtimeTurn {
		t.Errorf("%v left", left)
	}

	g = newRTRig(t)
	at := time.Now()
	var mu sync.Mutex
	g.r.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	ran := make(chan struct{})
	g.gate.addon = func(ctx context.Context) (string, bool) {
		mu.Lock()
		at = at.Add(haToolWait + time.Second)
		mu.Unlock()
		AskLonger(ctx, Longer{Addon: "Cam", For: 20 * time.Second})
		close(ran)
		return "Step 2.", false
	}
	_ = g.r.Start("")
	s = g.waitDial(t)
	s.events <- realtime.Event{Kind: realtime.Call, CallID: "c", Name: "addon_cam_look", Args: `{}`}
	<-ran
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, e := range g.posted {
		if e.kind == evLonger {
			t.Error("a late answer opened longer listening")
		}
	}
}

// Through a whole realtime conversation: the open session is kept, told of nothing while nobody speaks,
// and given the turn and its sound once somebody does.
func TestLongerListeningKeepsTheRealtimeSession(t *testing.T) {
	g := newLongRig(t)
	rt := newRTRig(t)
	if err := config.Set().Wake(0).Realtime(true); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Wake(0).FollowUpTone(config.ToneNone); err != nil {
		t.Fatal(err)
	}
	c := g.c
	c.realtime, c.be = rt.r, rt.r
	_ = rt.r.Start("")
	s := rt.waitDial(t)
	waitUntilT(t, func() bool { return rt.r.remaining() > 0 })
	counts := func() (started, audio, ended int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.started, s.audio, s.ended
	}
	began, _, _ := counts()
	g.played(60 * time.Second)
	if c.phase != phaseListening || c.longer == nil {
		t.Fatalf("after the answer: %v", c.phase)
	}
	g.say(t, room(20*time.Second, 60))
	if started, audio, _ := counts(); started != began || audio != 0 {
		t.Errorf("in the quiet: %d more turns, %d samples", started-began, audio)
	}
	g.say(t, toneFor(400*time.Millisecond, 1500), room(3*time.Second, 60))
	g.run(t, func() bool { _, _, ended := counts(); return ended == 1 })
	if started, audio, _ := counts(); started != began+1 || audio < samplesIn(time.Second) {
		t.Errorf("spoken to: %d more turns, %d samples", started-began, audio)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.sess) != 1 {
		t.Errorf("%d sessions", len(rt.sess))
	}
}
