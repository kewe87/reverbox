package mute

import (
	"errors"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/led"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/privacy"
)

// The lines here: ownLine is a mute that is software's alone (the Spot, a panel, a GPIO echod drives);
// twoPartLine (pressed_test.go) is the Echo 2nd gen on Linux 6.1, whose kernel flips the button's half on
// a press; keypadLine is its Fire OS 6 keypad driver, one state that the press flips; latchOnly is a
// latch software sets and cannot release.

type ownLine struct {
	muted     bool
	failOwn   bool
	releases  int
	cannotCut bool
}

func (l *ownLine) Get() (bool, error) { return l.muted, nil }
func (l *ownLine) Toggle() (bool, error) {
	l.muted = !l.muted
	return l.muted, nil
}
func (l *ownLine) Set(muted bool) error {
	if muted && l.cannotCut {
		return errors.New("no")
	}
	l.muted = muted
	return nil
}
func (l *ownLine) HardwareActs(bool) bool { return false }
func (l *ownLine) Lag() time.Duration     { return 0 }
func (l *ownLine) ReleaseOwn() error {
	l.releases++
	if l.failOwn {
		return errors.New("stuck")
	}
	l.muted = false
	return nil
}

func (l *twoPartLine) ReleaseOwn() error { l.soft = false; return nil }

type keypadLine struct{ ownLine }

func (k *keypadLine) HardwareActs(bool) bool { return true }
func (k *keypadLine) OneState()              {}

type latchOnly struct{ muted bool }

func (l *latchOnly) Get() (bool, error)     { return l.muted, nil }
func (l *latchOnly) Set(m bool) error       { l.muted = l.muted || m; return nil }
func (l *latchOnly) Toggle() (bool, error)  { return l.muted, nil }
func (l *latchOnly) HardwareActs(bool) bool { return true }
func (l *latchOnly) Lag() time.Duration     { return 0 }

// room is a mute under test, with what it saved, what it told and whether somebody brought it back.
type room struct {
	*Mute
	saved   []bool
	changed []bool
	unmuted int
	down    bool
}

func inRoom(line privacy.Mute) *room {
	r := &room{Mute: &Mute{sw: &esphome.Switch{}, line: line}}
	r.store = func(v bool) { r.saved = append(r.saved, v) }
	// What announced does of this: a move somebody asked for is kept.
	r.announce = func(muted, asked bool) {
		if asked {
			r.save(muted)
		}
	}
	r.button = func() (bool, time.Time) { return r.down, time.Now() }
	r.Changed.Listen(func(v bool) { r.changed = append(r.changed, v) })
	r.Unmuted.Listen(func(struct{}) { r.unmuted++ })
	return r
}

func (r *room) empty()    { r.ForRoom(func() bool { return true }) }
func (r *room) somebody() { r.ForRoom(func() bool { return false }) }

func (r *room) check(t *testing.T, when string, muted, byRoom bool) {
	t.Helper()
	is, _ := r.line.Get()
	if is != muted || r.sw.Get() != muted || r.ByRoom() != byRoom {
		t.Fatalf("%s: line %v, switch %v, the room's %v; want %v, %v, %v", when, is, r.sw.Get(), r.ByRoom(), muted, muted, byRoom)
	}
}

func TestTheRoomCutsAndGivesBack(t *testing.T) {
	for name, line := range map[string]privacy.Mute{"software": &ownLine{}, "6.1": &twoPartLine{}, "keypad": &keypadLine{}} {
		r := inRoom(line)
		r.empty()
		r.empty()
		r.check(t, name+": empty", true, true)
		if on, _ := r.MutedByUser(); on {
			t.Fatalf("%s: the room's mute counts as somebody's", name)
		}
		if got := r.ringFor("Breathe"); got != "" {
			t.Fatalf("%s: the ring runs %q over the room's mute", name, got)
		}
		r.somebody()
		r.check(t, name+": somebody there", false, false)
		if len(r.saved) != 0 || r.unmuted != 0 {
			t.Fatalf("%s: saved %v, unmuted %d: the room's mute is nobody's", name, r.saved, r.unmuted)
		}
		if len(r.changed) != 2 || !r.changed[0] || r.changed[1] {
			t.Fatalf("%s: followers told %v", name, r.changed)
		}
	}
}

// A mute somebody chose is neither taken over nor lifted.
func TestTheRoomNeverLiftsSomebodysMute(t *testing.T) {
	for name, tc := range map[string]struct {
		line privacy.Mute
		mute func(r *room)
	}{
		"the switch":              {&ownLine{}, func(r *room) { r.Set(true) }},
		"the button, on 6.1":      {&twoPartLine{button: true}, func(r *room) { r.sw.Set(true) }},
		"one not published yet":   {&ownLine{muted: true}, func(*room) {}},
		"restored, under the pin": {&twoPartLine{soft: true}, func(r *room) { r.sw.Set(true) }},
	} {
		r := inRoom(tc.line)
		tc.mute(r)
		r.empty()
		r.somebody()
		if is, _ := r.line.Get(); !is || r.ByRoom() {
			t.Errorf("%s: line %v, the room's %v: somebody's mute was touched", name, is, r.ByRoom())
		}
	}
}

// What somebody asks for while the room holds the microphones is theirs.
func TestTheSwitchTakesTheRoomsMuteOver(t *testing.T) {
	r := inRoom(&ownLine{})
	r.empty()
	r.Set(true)
	r.check(t, "switched on", true, false)
	if len(r.saved) != 1 || !r.saved[0] {
		t.Fatalf("saved %v", r.saved)
	}
	if led.HasRing && r.ringFor("Breathe") != "Breathe" {
		t.Fatal("somebody's mute does not show its ring")
	}
	r.somebody()
	r.check(t, "somebody there", true, false)

	r = inRoom(&twoPartLine{})
	r.empty()
	r.Set(false)
	r.check(t, "switched off", false, false)
	if r.unmuted != 1 || len(r.saved) != 1 || r.saved[0] {
		t.Fatalf("unmuted %d, saved %v", r.unmuted, r.saved)
	}
}

// The button on the room's mute is somebody who wants to be heard.
func TestAPressOnTheRoomsMute(t *testing.T) {
	line := &ownLine{}
	r := inRoom(line)
	r.empty()
	r.Toggle()
	r.check(t, "pressed", false, false)
	if r.unmuted != 1 || len(r.saved) != 1 || r.saved[0] {
		t.Fatalf("unmuted %d, saved %v", r.unmuted, r.saved)
	}

	// The keypad driver has given the microphones back before the tap arrives, and nothing is released
	// after it, which could only undo a second press.
	keypad := &keypadLine{}
	r = inRoom(keypad)
	r.empty()
	keypad.muted = false
	r.Toggle()
	r.check(t, "pressed on the keypad driver", false, false)
	if keypad.releases != 0 || r.unmuted != 1 {
		t.Fatalf("releases %d, unmuted %d", keypad.releases, r.unmuted)
	}
}

// On 6.1 the kernel flips the button's half on, over the room's software half: the room's goes, the
// button's mute stays as somebody's and is kept, and the next press gives the microphones back.
func TestAPressOnTheRoomsMuteWhereTheKernelHasAHalfOfItsOwn(t *testing.T) {
	line := &twoPartLine{}
	r := inRoom(line)
	r.empty()
	line.button = true
	r.Toggle()
	r.check(t, "first press", true, false)
	if line.soft || len(r.saved) != 1 || !r.saved[0] {
		t.Fatalf("software half %v, saved %v", line.soft, r.saved)
	}
	r.somebody()
	r.check(t, "somebody there", true, false)

	line.button = false
	r.Toggle()
	r.check(t, "second press", false, false)
	if r.unmuted != 1 {
		t.Fatalf("unmuted %d", r.unmuted)
	}
}

// A hold moved the button's half under the room's mute: giving the room's back leaves a mute that is
// somebody's, and kept.
func TestGivingBackLeavesTheButtonsHalf(t *testing.T) {
	line := &twoPartLine{}
	r := inRoom(line)
	r.empty()
	line.button = true
	r.somebody()
	r.check(t, "given back", true, false)
	if len(r.saved) != 1 || !r.saved[0] {
		t.Fatalf("saved %v", r.saved)
	}
}

func TestNothingMovesWhileTheButtonIsDown(t *testing.T) {
	r := inRoom(&ownLine{})
	r.down = true
	r.empty()
	r.check(t, "button down", false, false)
	r.down = false
	r.empty()
	r.down = true
	r.somebody()
	r.check(t, "button down on the room's mute", true, true)

	// A release that was lost is not waited for.
	r.button = func() (bool, time.Time) { return true, time.Now().Add(-time.Hour) }
	r.somebody()
	r.check(t, "button stuck", false, false)
}

// A release that fails is tried again, and a cut that fails is not called one.
func TestTheRoomTriesAgain(t *testing.T) {
	line := &ownLine{}
	r := inRoom(line)
	r.empty()
	line.failOwn = true
	r.somebody()
	r.check(t, "release failed", true, true)
	line.failOwn = false
	r.somebody()
	r.check(t, "tried again", false, false)

	line.cannotCut = true
	r.empty()
	r.check(t, "cut failed", false, false)
}

// A press that goes to a ring puts the line back as it was, which keeps nothing of the room's.
func TestARingPressKeepsNothingOfTheRooms(t *testing.T) {
	line := &keypadLine{}
	r := inRoom(line)
	r.empty()
	line.muted = false // the press
	r.keep()
	if len(r.saved) != 0 {
		t.Fatalf("saved %v", r.saved)
	}
}

func TestNoRoomMuteWhereSoftwareCannotGiveBack(t *testing.T) {
	line := &latchOnly{}
	r := inRoom(line)
	if r.RoomCanMute() {
		t.Fatal("offered on a latch software cannot release")
	}
	r.empty()
	r.check(t, "empty", false, false)
}
