//go:build !dot && !spot && reverbox

package display

import _ "embed"

// Reverbox's pictures, drawn by logo/reverbox/make.py. The start picture is the bootloader's
// (tools/boot-logo/*-reverbox.bin), pixel for pixel, and reverbox.png is the large mark.
var (
	//go:embed assets/reverbox.png
	reverboxLogoPNG []byte

	//go:embed assets/reverbox-start.png
	reverboxStartPNG []byte
)

func init() { logoPNG, startPNG = reverboxLogoPNG, reverboxStartPNG }

// brandPlainStart: Reverbox's start is the bootloader's picture from power-on to the clock, with
// nothing moving around it. The mark has lines of its own, which the arcs would double.
const brandPlainStart = true
