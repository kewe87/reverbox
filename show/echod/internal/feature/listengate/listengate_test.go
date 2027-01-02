//go:build !dot && (!reverbox || panel)

package listengate

import (
	"testing"
	"time"
)

type fake struct {
	lit, busy bool
	deaf      bool
	changes   int
}

func gate(only bool) (*Gate, *fake) {
	f := &fake{lit: true}
	g := build(func() bool { return f.lit }, func() bool { return f.busy },
		func(deaf bool) { f.deaf, f.changes = deaf, f.changes+1 })
	g.only = only
	return g, f
}

func TestOffListensAsBefore(t *testing.T) {
	g, f := gate(false)
	f.lit = false
	g.look(time.Now())
	if f.deaf || f.changes != 0 {
		t.Fatalf("with the setting off, a dark screen changed the microphones: %+v", f)
	}
}

func TestADarkScreenIsNotListenedAt(t *testing.T) {
	g, f := gate(true)
	now := time.Now()
	g.look(now)
	if f.deaf {
		t.Fatal("deaf on a lit screen")
	}
	f.lit = false
	g.look(now.Add(every))
	if !f.deaf {
		t.Fatal("listening on a dark screen")
	}
	f.lit = true
	g.look(now.Add(2 * every))
	if f.deaf {
		t.Fatal("still deaf after the screen came on")
	}
}

func TestWhatUsesTheMicrophoneIsFinished(t *testing.T) {
	g, f := gate(true)
	now := time.Now()
	f.busy = true
	g.look(now)
	f.lit = false // the screen goes off in the middle of the request
	g.look(now.Add(time.Minute))
	if f.deaf {
		t.Fatal("cut off while the request was going on")
	}
	f.busy = false
	g.look(now.Add(time.Minute + tail - every))
	if f.deaf {
		t.Fatal("cut off in the gap before a follow-up")
	}
	g.look(now.Add(time.Minute + tail))
	if !f.deaf {
		t.Fatal("listening on, after the request on a dark screen")
	}
}
