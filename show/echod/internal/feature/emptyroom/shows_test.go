//go:build !dot

package emptyroom

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

// A finger on a Show's screen is somebody there: the microphones are given back at the look it asks for,
// with no time passing.
func TestATouchGivesTheMicrophonesBack(t *testing.T) {
	g := cutRig(t)
	g.r.followScreen()
	select {
	case <-g.r.wake:
	default:
	}

	touch.Get().Down.Emit(true)
	select {
	case <-g.r.wake:
	default:
		t.Fatal("a touch asked for no look, so it waits for the next tick")
	}
	g.r.evaluate()
	if g.byRoom || g.r.mutedBy.Get() {
		t.Fatal("still muted after a touch")
	}
}

// What the camera sees is somebody there too, for as long as it sees them and the wait after.
func TestSomebodyTheCameraSees(t *testing.T) {
	g := cutRig(t)
	g.seen = true
	if g.pass(0) {
		t.Fatal("still muted with somebody in front of the camera")
	}
	if g.pass(time.Hour) {
		t.Fatal("muted while the camera sees somebody")
	}
	g.seen = false
	if g.pass(5*time.Minute - time.Second) {
		t.Fatal("muted before the wait since the camera last saw somebody")
	}
	if !g.pass(time.Second) {
		t.Fatal("never muted again")
	}
}
