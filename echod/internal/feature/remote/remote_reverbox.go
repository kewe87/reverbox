//go:build reverbox

// Package remote is not in the Reverbox edition: there is no remote API on the web port, no key for it
// and no switch. The setting a build with it saved is left as it is.
package remote

// Remote is the API that is not there.
type Remote struct{}

var none Remote

// Get is that API.
func Get() *Remote { return &none }

// SetOn does nothing: there is nothing to turn on.
func (*Remote) SetOn(bool) {}

// HasKey is whether a key has been made: never.
func HasKey() bool { return false }
