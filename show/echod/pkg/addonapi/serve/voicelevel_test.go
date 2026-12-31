package serve

import (
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func (d *fakeDevice) VoiceLevel(state string) float64 {
	if state == addonapi.VoiceReplying {
		return 1.5 // out of range on purpose
	}
	return 0.25
}

// levelsFor is the levels that arrive within d.
func levelsFor(t *testing.T, c *addonapi.Client, d time.Duration) []addonapi.VoiceLevel {
	t.Helper()
	var out []addonapi.VoiceLevel
	for end := time.After(d); ; {
		select {
		case ev := <-c.Events():
			if ev.Event != addonapi.EventVoiceLevel {
				continue
			}
			var l addonapi.VoiceLevel
			if err := ev.Decode(&l); err != nil {
				t.Fatal(err)
			}
			out = append(out, l)
		case <-end:
			return out
		}
	}
}

// Levels go only to a connection that asked, only while the device listens or replies, and about ten a
// second.
func TestVoiceLevels(t *testing.T) {
	r := newRig(t, everything)
	quiet, asking := r.dial(), r.dial()
	if err := asking.VoiceLevels(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if got := levelsFor(t, asking, 300*time.Millisecond); len(got) != 0 {
		t.Fatalf("levels with no turn: %v", got)
	}
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceListening})
	got := levelsFor(t, asking, time.Second)
	if n := len(got); n < 3 || n > 11 {
		t.Fatalf("%d levels in a second", n)
	}
	if got[0] != (addonapi.VoiceLevel{State: addonapi.VoiceListening, Level: 0.25}) {
		t.Fatalf("%+v", got[0])
	}
	if other := levelsFor(t, quiet, 300*time.Millisecond); len(other) != 0 {
		t.Fatalf("sent to one that did not ask: %v", other)
	}
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceReplying})
	if !slices.Contains(levelsFor(t, asking, 500*time.Millisecond), addonapi.VoiceLevel{State: addonapi.VoiceReplying, Level: 1}) {
		t.Fatal("no reply level, or not held to 1")
	}
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceThinking})
	levelsFor(t, asking, 300*time.Millisecond) // what was on its way
	if got := levelsFor(t, asking, 400*time.Millisecond); len(got) != 0 {
		t.Fatalf("levels while thinking: %v", got)
	}
	// Asked in the middle of a turn, and taken back.
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceListening})
	if err := quiet.VoiceLevels(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if len(levelsFor(t, quiet, 500*time.Millisecond)) == 0 {
		t.Fatal("asked during a turn and told nothing")
	}
	if err := quiet.VoiceLevels(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	levelsFor(t, quiet, 300*time.Millisecond)
	if got := levelsFor(t, quiet, 400*time.Millisecond); len(got) != 0 {
		t.Fatalf("still sent after off: %v", got)
	}
	r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceIdle})
}

func TestVoiceLevelsNeedVoiceEvents(t *testing.T) {
	r := newRig(t, func(dir string) Grant {
		g := everything(dir)
		g.Caps = slices.DeleteFunc(slices.Clone(g.Caps), func(c string) bool { return c == addonapi.CapVoiceEvents })
		return g
	})
	if err := r.dial().VoiceLevels(ctx(t), true); code(err) != addonapi.CodeDenied {
		t.Fatalf("voice.levels without voice.events: %v", err)
	}
}
