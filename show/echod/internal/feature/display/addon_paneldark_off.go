//go:build !dot && (!reverbox || spot || panel)

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

// A home view loading on a dark screen, and waited for, is the Reverbox edition's on a Show
// (homeview_dark_reverbox.go).

func (d *Display) panelLoadsDark() bool                                              { return false }
func (d *Display) panelDarkOffer(time.Time) time.Duration                            { return 0 }
func (d *Display) panelWakeFirst()                                                   {}
func (d *Display) panelLightHeld() bool                                              { return false }
func (d *Display) panelNightOut() bool                                               { return false }
func (d *Display) panelHomeNight(_ time.Time, on, _ bool) bool                       { return on }
func (d *Display) panelAwaitedFrame(time.Time, voice.State, time.Time) time.Duration { return 0 }
func (d *Display) panelTakeRefused(now time.Time) string                             { return d.panelHomeRefused(now) }
