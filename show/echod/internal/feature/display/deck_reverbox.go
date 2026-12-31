//go:build reverbox && !dot && !spot

package display

import (
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

// TECHO5 Deck (deck.go in the original) is not in the Reverbox edition: no page of buttons, and Tap on
// the clock does not offer it. A saved choice of it is kept and reads as Assist.

var _ = func() bool {
	clockTapsHere = slices.DeleteFunc(slices.Clone(clockTapsHere), func(c clockTap) bool { return c.value == "deck" })
	return true
}()

const deckBuilt = false

// deckPress is a press being shown on the deck's buttons; there are none.
type deckPress struct{}

func (d *Display) openDeck() bool { return false }

func (d *Display) deckShowing() bool { return false }

func (d *Display) deckGesture(touch.Gesture) {}

func (d *Display) deckScene(*scene, time.Time) {}

func deckFrameKey(scene, bool, bool) string { return "" }

func (d *Display) deckChanged(struct{}) {}

// The next two are deck.go's too, and the custom screens open by them as well (custom_screens.go).

// bottomEdge is the strip along the bottom of the clock a swipe up has to start in, in the layout's
// sizes; above it a swipe up is the volume.
const bottomEdge = 90

func (d *Display) fromBottomEdge(y int) bool {
	return d.r != nil && y >= d.r.h-d.r.s(bottomEdge)
}

func (d *Display) onClock() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.showingPlaying && !time.Now().Before(d.weatherUntil)
}
