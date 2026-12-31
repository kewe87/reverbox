package mute

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/privacy"
)

// showLine is the 2nd gen Shows' mute: a software cut beside the button's latch, which only the button
// lets go of, and no light for the software cut.
type showLine struct{ twoPartLine }

func (l *showLine) ReleaseOwn() error          { l.soft = false; return nil }
func (l *showLine) SoftwareMuted() bool        { return l.soft }
func (l *showLine) WithoutRoom() (bool, error) { return l.button, nil }

func (r *room) onScreen(t *testing.T, when string, muted, unlit bool) {
	t.Helper()
	is, err := r.MutedByUser()
	if err != nil {
		t.Fatal(err)
	}
	if is != muted || (is && r.UnlitMute()) != unlit {
		t.Fatalf("%s: the screen says muted %v, unlit %v; want %v, %v", when, is, is && r.UnlitMute(), muted, unlit)
	}
}

// The room's mute stands nowhere on the screen, while the switch in Home Assistant says it.
func TestTheRoomsMuteIsNotOnTheScreen(t *testing.T) {
	r := inRoom(&showLine{})
	r.empty()
	r.check(t, "empty", true, true)
	r.onScreen(t, "the room's", false, false)
	if r.UnlitMute() {
		t.Fatal("the room's mute counts as one the screen must say")
	}
	if got := r.ringFor("Breathe"); got != "" {
		t.Fatalf("the ring runs %q over the room's mute", got)
	}
	r.somebody()
	r.onScreen(t, "given back", false, false)
}

// Somebody's own mute is said on the screen and stays, whatever the room does.
func TestSomebodysMuteStaysOnTheScreen(t *testing.T) {
	line := &showLine{}
	r := inRoom(line)
	r.Set(true)
	r.empty()
	r.somebody()
	r.check(t, "their own", true, false)
	r.onScreen(t, "their own", true, true)

	// The button's latch under the room's cut is said too.
	line = &showLine{}
	r = inRoom(line)
	r.empty()
	line.button = true
	r.onScreen(t, "button under the room's", true, false)
}

// The switch on the screen shows microphones on over the room's mute, and turning it off there makes the
// mute somebody's.
func TestTheScreensSwitchOverTheRoomsMute(t *testing.T) {
	r := inRoom(&showLine{})
	r.empty()
	r.Flip()
	r.check(t, "switched off on the screen", true, false)
	r.somebody()
	r.check(t, "somebody there", true, false)
}

// The camera is told which cut is the room's, and no longer once it is not.
func TestTheCameraIsToldOfTheRoomsCut(t *testing.T) {
	line := &showLine{}
	r := inRoom(line)
	cameraOff := func() bool {
		t.Helper()
		off, err := privacy.CameraOff(line)
		if err != nil {
			t.Fatal(err)
		}
		return off
	}
	r.empty()
	if cameraOff() {
		t.Fatal("the room's mute holds the camera off")
	}
	r.Set(true)
	if !cameraOff() {
		t.Fatal("somebody's mute leaves the camera on")
	}
	r.Set(false)
	r.empty()
	r.somebody()
	line.soft = true // a mute from elsewhere, after the room's was given back
	if !cameraOff() {
		t.Fatal("the room's note outlived its mute")
	}
}
