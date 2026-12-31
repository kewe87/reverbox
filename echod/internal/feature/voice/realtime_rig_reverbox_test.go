//go:build reverbox

package voice

import "testing"

// directShippedHere is whether this edition has realtime voice (and the direct pipeline).
func directShippedHere() bool { return false }

// noDial skips a test of realtime voice itself, which this edition does not have.
func noDial(t *testing.T, _ *rtBackend) {
	t.Helper()
	t.Skip("no realtime voice in this edition")
}
