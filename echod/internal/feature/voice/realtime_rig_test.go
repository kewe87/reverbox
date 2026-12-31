//go:build !reverbox

package voice

import (
	"context"
	"errors"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/realtime"
)

// directShippedHere is whether this edition has realtime voice (and the direct pipeline).
func directShippedHere() bool { return true }

// noDial keeps a test's realtime turn off the network: the session fails to open.
func noDial(t *testing.T, r *rtBackend) {
	t.Helper()
	r.dial = func(context.Context, realtime.Config) (rtSession, error) {
		return nil, errors.New("not dialed in test")
	}
	t.Cleanup(func() { _ = r.Stop(); r.counting.Wait() })
}
