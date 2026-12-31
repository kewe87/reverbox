package voice

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// Everything timed against the device's own sound assumes the microphones hear it about as long after it
// is queued as the speaker's latency says, with HardwareTail to spare. A tablet, whose whole path through
// Android is measured while something plays (mic.EchoDelay), can be most of a second behind that: the
// end of its own wake sound then arrives after the turn has started trusting what it hears, is taken for
// speech, and ends the turn before the person says anything.

// echoMeasured is mic.EchoDelay; a test stands in a delay of its own.
var echoMeasured = mic.EchoDelay

// echoDelay is how long after a sound is queued the microphones hear it: output, the speaker's latency,
// or the measured delay where that is longer. Until one is measured it is output, since what follows
// from this leaves audio out, and too long a delay would leave out the person.
func echoDelay(output time.Duration) time.Duration {
	if d, measured := echoMeasured(); measured {
		return max(output, d)
	}
	return output
}

// toneHeard is toneEnds as the microphones have it: how long after a turn opens its wake sound can still
// be in what they capture. Audio is left out up to here.
func toneHeard(slot int, followUp bool) time.Duration {
	output := speaker.Get().Latency()
	return toneEnds(slot, followUp) + echoDelay(output) - output
}

// toneDeaf is how long after a turn opens the end of speech is not to be judged by what is heard:
// toneHeard, and before any delay has been measured, as if it were the longest there is. That only makes
// the end of speech wait, and costs no words.
func toneDeaf(slot int, followUp bool) time.Duration {
	d, measured := echoMeasured()
	if measured {
		return toneHeard(slot, followUp)
	}
	return toneEnds(slot, followUp) + max(d-speaker.Get().Latency(), 0)
}
