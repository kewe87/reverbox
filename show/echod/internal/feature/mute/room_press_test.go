package mute

import "testing"

// The first press of the mute button while an empty room holds the microphones, on the lines whose
// button has a latch of its own. Where software alone holds the microphones, room_test.go has it: that
// press brings them back. A latch is set by the hardware on the press itself and software can't let it
// go, so there the first press ends the room's mute, leaves the button's, and the second one unmutes.

// savedShowLine is the 2nd gen Shows' line: only the software half is kept for the next start.
type savedShowLine struct{ showLine }

func (l *savedShowLine) Saved() bool { return l.soft }

func TestTheFirstPressOnTheRoomsMuteOnAShow(t *testing.T) {
	line := &savedShowLine{}
	r := inRoom(line)
	r.empty()

	line.button = true // the hardware sets the latch as the button goes down
	r.Toggle()
	r.check(t, "first press", true, false)
	if line.soft || r.UnlitMute() {
		t.Fatal("the room's software mute was left under the button's")
	}
	if len(r.saved) != 1 || r.saved[0] {
		t.Fatalf("saved %v: the room's mute became a mute of their own to restore", r.saved)
	}

	line.button = false // the second press releases it
	r.Toggle()
	r.check(t, "second press", false, false)
	if r.unmuted != 1 || len(r.saved) != 2 || r.saved[1] {
		t.Fatalf("unmuted %d, saved %v", r.unmuted, r.saved)
	}
}

// roomLatchLine is a latch that software can set, read apart from the software mute beside it, which the
// room can take back: a press on it is saved as the button's.
type roomLatchLine struct{ latchLine }

func (l *roomLatchLine) ReleaseOwn() error { l.soft = false; return nil }

func TestTheFirstPressOnTheRoomsMuteWhereThePressIsSaved(t *testing.T) {
	line := &roomLatchLine{latchLine{canSet: true}}
	line.acts = true
	r := inRoom(line)
	var byButton []bool
	r.storeButton = func(v bool) { byButton = append(byButton, v) }
	r.empty()
	if len(r.saved) != 0 || len(byButton) != 0 {
		t.Fatalf("the room's own cut was saved: %v, by button %v", r.saved, byButton)
	}

	line.latched = true
	r.Toggle()
	r.check(t, "first press", true, false)
	if line.soft || len(byButton) != 1 || !byButton[0] {
		t.Fatalf("software half %v, by button %v", line.soft, byButton)
	}
	r.Set(false)
	r.check(t, "switched off from Home Assistant over the button's", true, false)

	line.latched = false
	r.Toggle()
	r.check(t, "second press", false, false)
	if len(byButton) != 2 || byButton[1] || r.saved[len(r.saved)-1] {
		t.Fatalf("saved %v, by button %v", r.saved, byButton)
	}

	// And the room takes them again, with nothing of the press left over.
	r.empty()
	r.check(t, "empty again", true, true)
	r.somebody()
	r.check(t, "somebody there again", false, false)
}
