//go:build !dot && !spot && reverbox

package display

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"sync"
	"time"

	picscale "golang.org/x/image/draw"
)

// Reverbox's pictures, drawn by logo/reverbox/make.py. The start picture is the bootloader's
// (tools/boot-logo/*-reverbox.bin), pixel for pixel, and reverbox.png is the large mark with its
// middle where the splash's arcs start from.
var (
	//go:embed assets/reverbox.png
	reverboxLogoPNG []byte

	//go:embed assets/reverbox-start.png
	reverboxStartPNG []byte

	//go:embed assets/reverbox-lockup.png
	reverboxLockupPNG []byte

	//go:embed assets/reverbox-word.png
	reverboxWordPNG []byte
)

func init() { logoPNG, startPNG = reverboxLogoPNG, reverboxStartPNG }

const (
	// lockupSize is the still picture's mark and lettering against the panel's short side.
	lockupSize = 0.62
	// ringWord is the lettering's width under the ring, against the ring's side.
	ringWord = 0.42
)

func brandPicture(name string, data []byte) image.Image {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		slog.Error("decoding a brand picture failed", "picture", name, "err", err)
		return nil
	}
	return img
}

var (
	lockupPicture = sync.OnceValue(func() image.Image { return brandPicture("lockup", reverboxLockupPNG) })
	wordPicture   = sync.OnceValue(func() image.Image { return brandPicture("word", reverboxWordPNG) })
)

// brandStill draws the still picture of the Jarvis look: its background, as the turning ring will have
// it, with the mark and the lettering where the ring comes to be. Every other look's still is the
// splash's first frame, which is the start picture.
func brandStill(dst *image.RGBA) bool {
	if skin() != skinJarvis {
		return false
	}
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	bg, src := skinBgImage(skinPack(), w, h), lockupPicture()
	if bg == nil || src == nil {
		return false
	}
	draw.Draw(dst, dst.Rect, bg, image.Point{}, draw.Src)
	lh := int(lockupSize * float64(min(w, h)))
	lw := lh * src.Bounds().Dx() / src.Bounds().Dy()
	at := dst.Rect.Min.Add(image.Pt((w-lw)/2, (h-lh)/2))
	picscale.CatmullRom.Scale(dst, image.Rectangle{Min: at, Max: at.Add(image.Pt(lw, lh))}, src, src.Bounds(), draw.Over, nil)
	return true
}

// ringWordScaled keeps the lettering scaled to the last width asked for: the start draws it every frame.
var ringWordScaled struct {
	sync.Mutex
	img *image.RGBA
}

func ringWordAt(width int) *image.RGBA {
	src := wordPicture()
	if src == nil || width <= 0 {
		return nil
	}
	ringWordScaled.Lock()
	defer ringWordScaled.Unlock()
	if ringWordScaled.img == nil || ringWordScaled.img.Rect.Dx() != width {
		img := image.NewRGBA(image.Rect(0, 0, width, width*src.Bounds().Dy()/src.Bounds().Dx()))
		picscale.CatmullRom.Scale(img, img.Rect, src, src.Bounds(), draw.Src, nil)
		ringWordScaled.img = img
	}
	return ringWordScaled.img
}

// brandCorner writes the lettering small in the bottom right corner, the one place clear of both the
// ring and the arcs of the background behind it (side is the ring's). It stops where the waiting lines
// start (waitingAfter): a long one would reach it.
func brandCorner(dst *image.RGBA, side int, elapsed time.Duration) {
	if elapsed >= waitingAfter {
		return
	}
	img := ringWordAt(int(ringWord * float64(side)))
	if img == nil {
		return
	}
	margin := dst.Rect.Dy() / 20
	at := dst.Rect.Max.Sub(image.Pt(img.Rect.Dx()+margin, img.Rect.Dy()+margin))
	draw.Draw(dst, img.Rect.Add(at), img, image.Point{}, draw.Over)
}

// startFade is how long the start takes to go over from the still picture to the turning ring.
const startFade = 1500 * time.Millisecond

// stillKept is the still picture at the last size asked for: the fade draws it every frame.
var stillKept struct {
	sync.Mutex
	img *image.RGBA
}

// brandFade lays the still picture over dst, the start's frame at elapsed, less of it each frame: the
// first is the still picture itself, and after startFade none of it is left.
func brandFade(dst *image.RGBA, elapsed time.Duration) {
	if elapsed >= startFade {
		return
	}
	stillKept.Lock()
	defer stillKept.Unlock()
	if size := dst.Rect.Size(); stillKept.img == nil || stillKept.img.Rect.Size() != size {
		img := image.NewRGBA(image.Rectangle{Max: size})
		if !brandStill(img) {
			return
		}
		stillKept.img = img
	}
	left := image.NewUniform(color.Alpha{uint8(255 * (startFade - elapsed) / startFade)})
	draw.DrawMask(dst, dst.Rect, stillKept.img, image.Point{}, left, image.Point{}, draw.Over)
}
