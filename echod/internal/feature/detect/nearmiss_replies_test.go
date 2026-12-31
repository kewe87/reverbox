package detect

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// repliesDeck is a deck with a reply or an announcement playing, wired to the real Wake word during
// replies setting.
func repliesDeck(t *testing.T, on bool) *deck {
	t.Helper()
	fakes(t)
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	was := config.Get().Wake.DeafInReplies
	t.Cleanup(func() { _ = config.Set().DeafInReplies(was) })
	if err := config.Set().DeafInReplies(!on); err != nil {
		t.Fatal(err)
	}
	k := newDeck()
	k.playing, k.replying = false, true
	k.d.deaf = newDucker().deaf
	return k
}

// The two ways a near miss of the stop word reaches the ducker: under NearMiss and over it.
var stopNearMisses = []struct {
	why  string
	miss func(k *deck)
}{
	{"faint, 0.31", func(k *deck) { k.d.faint(StopSlot, 0.31) }},
	{"near, 0.6", func(k *deck) { k.d.heard(StopSlot, 0.6) }},
}

func TestRepliesOffAHalfStopLeavesTheReplyAlone(t *testing.T) {
	for _, c := range stopNearMisses {
		k := repliesDeck(t, false)
		c.miss(k)
		if len(k.quieted) != 0 || k.scored != 0 {
			t.Errorf("%s: quieted %v, scored %d, want the reply left alone", c.why, k.quieted, k.scored)
		}
	}
}

func TestRepliesOnAHalfStopTurnsTheReplyDown(t *testing.T) {
	for _, c := range stopNearMisses {
		k := repliesDeck(t, true)
		c.miss(k)
		if len(k.quieted) != 1 || !k.quieted[0] {
			t.Errorf("%s: quieted %v, want the reply turned down", c.why, k.quieted)
		}
	}
}

// A ring and a call have to be talked over, whatever the setting says about replies.
func TestRepliesOffARingOrACallIsStillTurnedDown(t *testing.T) {
	for _, c := range stopNearMisses {
		k := repliesDeck(t, false)
		k.ringing, k.replying = true, false
		c.miss(k)
		if k.hushes != 1 {
			t.Errorf("%s over a ring: hushes %d, want 1", c.why, k.hushes)
		}

		// Something being said while a ring sounds.
		k = repliesDeck(t, false)
		k.ringing = true
		c.miss(k)
		if k.hushes != 1 || len(k.quieted) != 1 {
			t.Errorf("%s over a ring and a voice: hushes %d, quieted %v", c.why, k.hushes, k.quieted)
		}

		// A call's ring and its far end play as voice.
		k = repliesDeck(t, false)
		k.d.calling = func() bool { return true }
		c.miss(k)
		if len(k.quieted) != 1 || !k.quieted[0] {
			t.Errorf("%s over a call: quieted %v, want it turned down", c.why, k.quieted)
		}
	}
}

// A "stop" that fires still ends what is being said with the setting off.
func TestRepliesOffAClearStopStillEndsTheReply(t *testing.T) {
	repliesDeck(t, false)
	h := heard{speaking: !wakeInReplies(), answering: true}
	if got := routeFor(StopSlot, h); got != routeInterrupt {
		t.Errorf("stop word over a reply with the setting off: route %v, want interrupt", got)
	}
}
