//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/draw"
	"sync"
	"time"

	picscale "golang.org/x/image/draw"
)

// The start in the Jarvis skin: its background picture with its ring turning in the middle, in place
// of the TECHO5 mark and its arcs. Nothing is in the ring, and the lines that say what the start
// waits for go below it.

const (
	// jarvisStartRing is the ring's side against the panel's short side: as large as leaves the two
	// waiting lines clear below it.
	jarvisStartRing = 0.72

	// jarvisStartFPS is how fast the ring turns, as fast as it does while it listens.
	jarvisStartFPS = 5
)

// jarvisSpin is the ring's loop, the turn look's own frames. Only these are decoded here: the still
// picture is drawn by a process of its own early in a start (BootStill).
var jarvisSpin = sync.OnceValue(func() []*image.RGBA {
	tf := builtinTurnFrames(turnJarvis)
	names := tf.Pack.Phases["listening"].Frames
	out := make([]*image.RGBA, len(names))
	for i, n := range names {
		img, err := decodeTurnFrame(tf.Frames[n].Data)
		if err != nil {
			panic(fmt.Sprintf("display: built-in turn frame %q: %v", n, err))
		}
		out[i] = img
	}
	return out
})

// jarvisScaled keeps the loop scaled to the last side asked for.
var jarvisScaled struct {
	sync.Mutex
	side   int
	frames []*image.RGBA
}

func jarvisSpinAt(side, i int) *image.RGBA {
	src := jarvisSpin()
	jarvisScaled.Lock()
	defer jarvisScaled.Unlock()
	if jarvisScaled.side != side {
		jarvisScaled.side, jarvisScaled.frames = side, make([]*image.RGBA, len(src))
	}
	i %= len(src)
	if jarvisScaled.frames[i] == nil {
		out := image.NewRGBA(image.Rect(0, 0, side, side))
		picscale.ApproxBiLinear.Scale(out, out.Rect, src[i], src[i].Rect, draw.Src, nil)
		jarvisScaled.frames[i] = out
	}
	return jarvisScaled.frames[i]
}

// drawSkinStart draws the start picture of the skin in force at elapsed, and whether that skin has
// one of its own. A brand with a plain start (brandPlainStart) shows its mark under every skin.
func drawSkinStart(dst *image.RGBA, elapsed time.Duration) bool {
	if brandPlainStart || skin() != skinJarvis {
		return false
	}
	p := skinPack()
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	bg := skinBgImage(p, w, h)
	side := int(jarvisStartRing * float64(min(w, h)))
	if bg == nil || side <= 0 {
		return false
	}
	draw.Draw(dst, dst.Rect, bg, image.Point{}, draw.Src)
	f := jarvisSpinAt(side, int(elapsed*jarvisStartFPS/time.Second))
	at := dst.Rect.Min.Add(image.Pt((w-side)/2, (h-side)/2))
	draw.Draw(dst, f.Rect.Add(at), f, image.Point{}, draw.Over)
	return true
}
