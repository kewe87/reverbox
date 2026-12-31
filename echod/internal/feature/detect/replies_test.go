package detect

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// sayingSomething has a voice playing for the rest of the test.
func sayingSomething(t *testing.T) {
	t.Helper()
	was := voiceSounding
	voiceSounding = func() bool { return true }
	t.Cleanup(func() { voiceSounding = was })
}

// During a call the far end plays as voice: Wake word during calls alone decides there, and Wake word
// during replies is back as soon as the call has ended.
func TestRepliesOffLeavesACallToTheCallsSetting(t *testing.T) {
	repliesDeck(t, false)
	sayingSomething(t)

	for _, c := range []struct {
		why      string
		phase    phone.Phase
		callWake bool
		want     route
	}{
		{"on a call, during calls on", phone.Talking, true, routeTurn},
		{"on a call, during calls off", phone.Talking, false, routeIgnore},
		{"an announcement, no call", phone.Idle, true, routeIgnore},
	} {
		h := heard{phase: c.phase, callWake: c.callWake, speaking: speakingOver(c.phase)}
		if got := routeFor(0, h); got != c.want {
			t.Errorf("%s: route %v, want %v", c.why, got, c.want)
		}
	}
}

// A wake the device was not sure of is not offered for confirming while it speaks with the setting off.
func TestRepliesOffACandidateIsNotOfferedWhileSpeaking(t *testing.T) {
	for _, c := range []struct {
		on   bool
		want int
	}{{false, 0}, {true, 1}} {
		repliesDeck(t, c.on)
		sayingSomething(t)
		offered := 0
		offerCandidate(0, func() { offered++ })
		if offered != c.want {
			t.Errorf("setting on %v, speaking: offered %d times, want %d", c.on, offered, c.want)
		}
	}
}
