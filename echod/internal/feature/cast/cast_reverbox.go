//go:build reverbox

// Package cast is not in the Reverbox edition: nothing is started, nothing listens, and the screen's
// questions find nobody casting. The settings and pairing a build with it saved are left as they are.
package cast

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hook"
)

// Feature is the receiver that is not there.
type Feature struct {
	// Changed fires when there is something new to draw: never.
	Changed hook.Hook[struct{}]
}

var none Feature

// Get is that receiver.
func Get() *Feature { return &none }

func (f *Feature) SetEnabled(bool)       {}
func (f *Feature) ShowPairing(bool)      {}
func (f *Feature) PairingShown() bool    { return false }
func (f *Feature) PairingLink() string   { return "" }
func (f *Feature) SeenNames() []string   { return nil }
func (f *Feature) Asking() string        { return "" }
func (f *Feature) AskID() uint64         { return 0 }
func (f *Feature) Decide(bool)           {}
func (f *Feature) SetScreen(int, int)    {}
func (f *Feature) Active() bool          { return false }
func (f *Feature) Stop()                 {}
func (f *Feature) Title() string         { return "" }
func (f *Feature) Draw(*image.RGBA) bool { return false }
