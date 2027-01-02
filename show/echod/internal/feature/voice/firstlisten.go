package voice

import (
	"math"
	"slices"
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

// A steady noise, an extractor hood or a fan, is as loud after the word as before it and can be well
// within talkOff of the word. So what follows the word also has to stand out from the room as it was
// before the word.
const (
	// roomReach is how far ahead of the word's level window the room is listened to.
	roomReach = 2 * time.Second
	// roomLeast is the least of it that says anything about the room.
	roomLeast = 500 * time.Millisecond
	// roomQuantile is which of its half windows, from the quietest up, is the room's level: a low one,
	// so that talk and clatter before the word do not count as the room.
	roomQuantile = 0.2
	// roomOver is how far above the room's level still counts as the room (5 dB): more than a steady
	// noise swings, less than a voice barely above it adds.
	roomOver = 1.8
)

// firstListen is a turn's wake sound that waits for the talker to stop.
type firstListen struct {
	peak float64 // the loudest the wake word was heard at, zero where it cannot be told
	room float64 // the room's level before the word, zero where it cannot be told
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

// roomLevel is the room's level in before, what was heard ahead of the wake word; zero where that is too
// little to tell.
func roomLevel(before []int16) float64 {
	if len(before) < samplesIn(roomLeast) {
		return 0
	}
	n := samplesIn(talkWindow) / 2
	var levels []float64
	for i := len(before); i >= n; i -= n {
		levels = append(levels, loudness(before[i-n:i]))
	}
	slices.Sort(levels)
	return levels[int(roomQuantile*float64(len(levels)-1))]
}

// wakeLevels is the wake word's level and the room's, from history that ends with the reach the word is
// looked for in.
func wakeLevels(history []int16, reach int) (peak, room float64) {
	word := max(len(history)-reach, 0)
	return loudest(history[word:]), roomLevel(history[:word])
}

// lastLevel is the level of the louder half of the last talkWindow of before, zero with less than that.
func lastLevel(before []int16) float64 {
	n := samplesIn(talkWindow)
	if len(before) < n {
		return 0
	}
	last := before[len(before)-n:]
	return max(loudness(last[:n/2]), loudness(last[n/2:]))
}

// dbfs is level in whole dB below full scale, for the log.
func dbfs(level float64) int {
	return int(math.Round(20 * math.Log10(max(level, 1)/32768)))
}

// roomDBFS is dbfs for a room's level, which may not be known.
func roomDBFS(room float64) any {
	if room <= 0 {
		return "unknown"
	}
	return dbfs(room)
}

// carryingOn reports whether someone who said the wake word at peak is still talking at the end of
// before. Either half of the last talkWindow will do, so a short pause after the word, or one between
// two syllables, is not taken for having stopped: wrong this way a sound is left out, wrong the other
// way the start of the request is.
//
// It also has to stand out from room, the level before the word. A room that was about as loud as the
// word itself says nothing, and is left out of it, as is one not known.
func carryingOn(before []int16, peak, room float64) bool {
	over := talkOff * peak
	if room*roomOver < peak {
		over = max(over, room*roomOver)
	}
	return peak > 0 && lastLevel(before) > over
}
