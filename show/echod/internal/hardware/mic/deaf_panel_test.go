//go:build panel

package mic

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/privacy"
)

// The user's mute is its own: muted, the device stays muted whatever the screen does.
func TestDeafLeavesTheMuteAsItWas(t *testing.T) {
	line, err := privacy.Microphone()
	if err != nil {
		t.Fatal(err)
	}
	if err := line.Set(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = line.Set(false); SetDeaf(false) })

	SetDeaf(true)
	SetDeaf(false) // the screen comes on again
	if muted, _ := line.Get(); !muted {
		t.Fatal("hearing again took the mute off")
	}
	if !silenced() {
		t.Fatal("muted, the microphones are handed on")
	}
}

// Deaf, the app has let the microphone go and sends zeros: that is not the microphone cut off by
// Android, which would show as muted.
func TestDeafZerosAreNotACutMicrophone(t *testing.T) {
	t.Cleanup(func() { SetDeaf(false) })
	second := make([]byte, Rate*2)
	c := &socketCapture{}
	SetDeaf(true)
	for range cutAfter + 2 {
		c.judge(second)
	}
	if c.flat.cut {
		t.Fatal("the app's zeros counted as a cut microphone")
	}
	SetDeaf(false)
	for range cutAfter + 2 {
		c.judge(second)
	}
	if !c.flat.cut {
		t.Fatal("a flat microphone is no longer noticed")
	}
}
