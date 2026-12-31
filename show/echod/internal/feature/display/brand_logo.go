//go:build !dot && !spot && !reverbox

package display

import (
	"image"
	"time"
)

// brandStill draws a brand's own still picture for the skin in force and says whether it did: TECHO5
// has none beyond the splash's first frame.
func brandStill(*image.RGBA) bool { return false }

// brandCorner writes the brand on the Jarvis start, and brandFade goes over from a still picture to
// its turning ring: TECHO5 writes nothing and has no picture of its own to go over from.
func brandCorner(*image.RGBA, int, time.Duration) {}

func brandFade(*image.RGBA, time.Duration) {}
