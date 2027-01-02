package mic

import "testing"

// The wake word is scored on the frames a listener is handed: deaf, a tone that would be heard comes
// through as silence, and hearing again brings it back.
func TestDeafHandsOnSilence(t *testing.T) {
	t.Cleanup(func() { SetDeaf(false) })
	s := testSource()
	frames, stop := s.Listen("deaf")
	defer stop()

	hear := func() (loudest int16) {
		s.broadcast(rawFrame(7, false))
		for _, v := range <-frames {
			loudest = max(loudest, v, -v)
		}
		return loudest
	}

	if hear() == 0 {
		t.Fatal("the tone is not heard to begin with")
	}
	SetDeaf(true)
	if got := hear(); got != 0 {
		t.Fatalf("deaf, a listener heard %d", got)
	}
	SetDeaf(false)
	if hear() == 0 {
		t.Fatal("hearing again, the tone does not come through")
	}
}
