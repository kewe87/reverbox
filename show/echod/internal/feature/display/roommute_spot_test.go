//go:build spot

package display

import "testing"

// The empty room's mute leaves the ring dark, and somebody's keeps it.
func TestTheRingStaysDarkForTheEmptyRoomsMute(t *testing.T) {
	if !(roundScene{muted: true}).mutedRimShown() {
		t.Fatal("somebody's mute has no ring")
	}
	if (roundScene{muted: true, roomMuted: true}).mutedRimShown() {
		t.Fatal("the empty room's mute draws the ring")
	}
}
