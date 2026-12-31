//go:build panel

package mic

import (
	"sync/atomic"
	"time"
)

// measuredLag is the measured delay in samples plus one, zero until there is one.
var measuredLag atomic.Int64

// noteLag records a delay the measurement has found, or confirmed.
func noteLag(samples int64) { measuredLag.Store(samples + 1) }

// EchoDelay is how long after a sound leaves for the speaker the microphones hear it, as measured
// while something played (capture_panel.go), which on a tablet can be most of a second. measured is
// false until it has been, and delay is then the longest the measurement searches for.
func EchoDelay() (delay time.Duration, measured bool) {
	if v := measuredLag.Load(); v > 0 {
		return time.Duration(v-1) * time.Second / Rate, true
	}
	return time.Duration(maxLag*envBlock) * time.Second / Rate, false
}
