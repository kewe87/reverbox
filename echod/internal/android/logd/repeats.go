package logd

import (
	"fmt"
	"io"
)

// repeatEvery is how often, in seconds, a line that goes on repeating is counted up in the log.
const repeatEvery = 600

// repeats keeps a line that is the one before it over again out of the fallback writer, which on the
// Linux images is the log on flash: its count is written when something else is said, or every
// repeatEvery. The live log and the lines sent to Home Assistant have every one. The handler's lock is
// held around it.
type repeats struct {
	last  string  // the level and words of the line written last
	more  int     // how often it has come again since
	since float64 // when it, or its count, was last written, in seconds of uptime
}

// holds is whether the line saying words at now is held back; where it is not, the count of the one
// before is written first. A nil repeats holds nothing back.
func (r *repeats) holds(w io.Writer, words string, now float64) bool {
	if r == nil {
		return false
	}
	if words == r.last {
		r.more++
		if now-r.since >= repeatEvery {
			r.tell(w, now)
		}
		return true
	}
	r.tell(w, now)
	r.last, r.since = words, now
	return false
}

// tell writes how often the last line came again, if it did.
func (r *repeats) tell(w io.Writer, now float64) {
	if r == nil || r.more == 0 || w == nil {
		return
	}
	fmt.Fprintf(w, "I [%8.2f] the line above came %d more times\n", now, r.more)
	r.more, r.since = 0, now
}
