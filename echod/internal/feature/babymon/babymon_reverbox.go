//go:build reverbox

// Package babymon is not in the Reverbox edition: no page on the web port serves the room's sound, and
// nothing listens in. The settings a build with it saved are left as they are.
package babymon

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// Feature is the baby monitor that is not there.
type Feature struct {
	// Changed never fires.
	Changed hook.Hook[struct{}]
}

var none Feature

// Get is that monitor.
func Get() *Feature { return &none }

// Shown is whether the screen marks somebody listening: nobody does.
func Shown() bool { return false }

// Dim is whether the ring is dimmed for somebody listening: it is not.
func Dim() bool { return false }

// Listening is whether anybody is listening now: nobody is, so nothing waits for it, an update's install
// included.
func Listening() bool { return false }
