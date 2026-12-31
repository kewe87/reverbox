//go:build reverbox

// Package deck is not in the Reverbox edition: there is no page of buttons, nothing connects to OBS
// Studio or to a computer's agent, and nothing presses there. The settings a build with it saved are
// left as they are.
package deck

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// Feature is the deck that is not there.
type Feature struct {
	// Changed never fires.
	Changed hook.Hook[struct{}]
}

var none Feature

// Get is that deck.
func Get() *Feature { return &none }
