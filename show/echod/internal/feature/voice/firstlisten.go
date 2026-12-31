package voice

import (
	"math"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/wakeword"
)

// A wake sound that is a recording of the owner's own is kept out of what is sent (ownTone). Played as
// the word is heard, it would take out the start of a request said in one breath with the word, and no
// audio ahead of the sound could tell: there is hardly any. So such a sound waits until the audio pump
// has listened on past the word, and plays only for someone who has stopped there.

// listenFirstFor is how long after the wake word was heard the pump listens before it decides: the end
// of the word itself (talkWordOver) and then long enough to hear someone go on.
const listenFirstFor = 350 * time.Millisecond

// talkWordReach is how far ahead of where the word was heard its level is looked for.
const talkWordReach = 800 * time.Millisecond

// firstListen is a turn's wake sound that waits for the talker to stop.
type firstListen struct {
	peak float64 // the loudest the wake word was heard at, zero where it cannot be told
	play func()
}

// listensFirst reports whether slot's wake sound has to wait: a recording of the owner's own with the
// echo canceller on. With it off the turn waits the sound out instead (holdsForTone).
func listensFirst(slot int) bool {
	if !wakeword.Tones(slot, false) || holdsForTone(slot, false) {
		return false
	}
	_, own := wakeword.OwnChimeLength(slot, false)
	return own
}

// answeredLive reports whether slot's turns go to an add-on's live voice (backendFor), whose audio does
// not pass through the pump.
func answeredLive(slot int) bool {
	if w := config.Get().Wake.Words; config.DirectBuilt && slot >= 0 && slot < len(w) && w[slot].Realtime {
		return false
	}
	return talkAddon(slot) != ""
}

// loudness is the RMS of s.
func loudness(s []int16) float64 {
	if len(s) == 0 {
		return 0
	}
	var sum float64
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(s)))
}

// loudest is the loudness of s's loudest half window.
func loudest(s []int16) float64 {
	n := samplesIn(talkWindow) / 2
	var peak float64
	for i := 0; i+n <= len(s); i += n {
		peak = max(peak, loudness(s[i:i+n]))
	}
	return peak
}

// carryingOn reports whether someone who said the wake word at peak is still talking at the end of
// before. Either half of the last talkWindow will do, so a short pause after the word, or one between
// two syllables, is not taken for having stopped: wrong this way a sound is left out, wrong the other
// way the start of the request is.
func carryingOn(before []int16, peak float64) bool {
	n := samplesIn(talkWindow)
	if peak <= 0 || len(before) < n {
		return false
	}
	last := before[len(before)-n:]
	return max(loudness(last[:n/2]), loudness(last[n/2:])) > talkOff*peak
}
