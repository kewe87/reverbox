//go:build !panel

package mic

import "time"

// EchoDelay is how much the path from the speaker to the microphones adds to what the speaker's own
// latency says. Nothing here: the card plays and records on one clock, and no delay is measured.
func EchoDelay() (delay time.Duration, measured bool) { return 0, true }
