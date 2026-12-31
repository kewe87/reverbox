//go:build reverbox

package voice

import "time"

// Realtime voice (realtime.go in the original) is not in the Reverbox edition: no turn is sent to a
// speech-to-speech model. config.DirectBuilt keeps every turn from choosing it, and what follows only
// satisfies the conversation's shared code.

// realtimeTurn is the longest a spoken-to-speech turn may run; an add-on's live turns keep it (live.go).
const realtimeTurn = 5 * time.Minute

type rtBackend struct{}

func newRealtime(func(event)) *rtBackend { return &rtBackend{} }

func (*rtBackend) Name() string             { return "realtime" }
func (*rtBackend) Ready() bool              { return false }
func (*rtBackend) Start(string) error       { return nil }
func (*rtBackend) Audio([]byte) error       { return nil }
func (*rtBackend) End() error               { return nil }
func (*rtBackend) Stop() error              { return nil }
func (*rtBackend) generation() int          { return 0 }
func (*rtBackend) startFrom(int) error      { return nil }
func (*rtBackend) resume(int) error         { return nil }
func (*rtBackend) remaining() time.Duration { return 0 }
