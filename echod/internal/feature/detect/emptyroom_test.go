package detect

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wake"
)

// In an empty room every word does nothing, but the stop word over a ring or over something being said.
func TestRouteForInAnEmptyRoom(t *testing.T) {
	for _, c := range []struct {
		name string
		slot int
		h    heard
		want route
	}{
		{"wake word", 0, heard{}, routeIgnore},
		{"second wake word", 1, heard{}, routeIgnore},
		{"wake word over a ring", 0, heard{ringing: true}, routeIgnore},
		{"wake word over an announcement", 0, heard{answering: true}, routeIgnore},
		{"command word", CommandSlot, heard{}, routeIgnore},
		{"stop word over music", StopSlot, heard{}, routeIgnore},
		{"stop word over a ring", StopSlot, heard{ringing: true}, routeInterrupt},
		{"stop word over an announcement", StopSlot, heard{answering: true}, routeInterrupt},
		{"stop word over a ring, takes", StopSlot, heard{ringing: true, takes: true}, routeInterrupt},
		{"stop word over a ring, on a call", StopSlot, heard{ringing: true, phase: phone.Talking}, routeEndRing},
	} {
		c.h.empty = true
		if got := routeFor(c.slot, c.h); got != c.want {
			t.Errorf("%s: route %d, want %d", c.name, got, c.want)
		}
	}
	if mayJoinNear(0, heard{empty: true}, false) {
		t.Error("a near miss in an empty room may be claimed for the nearest-device decision")
	}
}

// A near miss of a wake word in an empty room is somebody else's room: no ducked music, no hushed ring.
// The stop word said over a ring or a reply still gets its second try.
func TestNearMissInAnEmptyRoom(t *testing.T) {
	k := newDeck()
	empty := true
	k.d.empty = func() bool { return empty }

	k.d.heard(0, 0.6)
	k.d.heard(StopSlot, 0.6)
	if len(k.ducked) != 0 {
		t.Fatalf("music ducked in an empty room: %v", k.ducked)
	}
	k.ringing = true
	k.d.heard(0, 0.6)
	if k.hushes != 0 {
		t.Fatal("a wake word's near miss hushed the ring in an empty room")
	}
	k.d.heard(StopSlot, 0.6)
	if k.hushes != 1 {
		t.Fatalf("the stop word's near miss over a ring: %d hushes, want 1", k.hushes)
	}
	k.ringing, k.replying = false, true
	k.d.heard(StopSlot, 0.6)
	if len(k.quieted) != 1 {
		t.Fatalf("the stop word's near miss over a reply turned it down %d times, want 1", len(k.quieted))
	}

	empty, k.replying = false, false
	k.d.heard(0, 0.6)
	if len(k.ducked) != 1 {
		t.Fatalf("with somebody there the music is ducked: %v", k.ducked)
	}
}

// An add-on's wake word is refused in an empty room as the device's own is.
func TestReportAddonWakeInAnEmptyRoom(t *testing.T) {
	d, _ := newAddonDetectRig(t)
	d.lib.SetAddonWords([]wake.Model{{ID: "addon_w_alexa", Phrase: "Alexa (Wake)", Kind: wake.KindAddon, Addon: "w"}})
	d.load([]string{"addon_w_alexa"})
	d.empty = func() bool { return true }
	d.addonGates = &addonWakeGates{
		muted:       func() bool { return false },
		softwareCut: func() bool { return false },
		listening:   func() bool { return false },
	}
	if slot, reason := d.ReportAddonWake("w", "addon_w_alexa", 0.9, 0.5, d.addonNow(), 1000); slot != 0 || reason != "the room is empty" {
		t.Fatalf("got (%d, %q), want a refusal for the empty room", slot, reason)
	}
}
