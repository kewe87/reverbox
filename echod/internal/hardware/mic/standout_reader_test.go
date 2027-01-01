package mic

import (
	"math/rand/v2"
	"testing"
)

// captured is frame as the capture device hands it over: every microphone hears it, the loopback nothing.
func captured(frame []int16) []byte {
	const size = Bits / 8
	raw := make([]byte, len(frame)*Channels*size)
	for i, v := range frame {
		for c := range Channels {
			if c >= RefFirst && c < RefFirst+Refs {
				continue
			}
			at := (i*Channels + c) * size
			raw[at+1], raw[at+2] = byte(v), byte(uint16(v)>>8) // S24_3LE: the sample in the top 16 bits
		}
	}
	return raw
}

// The reader measures how far a voice stood out against the standout's own least (standoutLeast), not the
// leveler's: under the leveler's, a voice across a quiet room scored nothing (#1415).
func TestTheReaderScoresAVoiceUnderTheLevelersLeast(t *testing.T) {
	const gain, room, voice = 20, 0.3, 8
	s := New()
	s.leveler.atGain(gain)
	s.SetStandout(true)
	r := rand.New(rand.NewPCG(14, 15))
	read := func(frames int, voice float64) {
		for i := range frames {
			s.broadcastWithCut(captured(steadyFrame(r, i, room, voice)), false)
		}
	}
	read(500, 0)
	read(25, voice)
	if got := s.Standout(heardInTest); got < 5 {
		t.Errorf("a voice across a quiet room scores %.1f through the reader, want 5 or more", got)
	}
}
