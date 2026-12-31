//go:build linux

package panel

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The Jarvis look, as the dashboard has it: near black with a fine grid, square panels with a thin line,
// cyan for the way to go, orange for what warns, a yellow ring that breathes with nothing in it.
var (
	colBack   = color.RGBA{0x04, 0x07, 0x0c, 0xff}
	colCyan   = color.RGBA{0x4f, 0xd8, 0xff, 0xff}
	colAmber  = color.RGBA{0xff, 0xb3, 0x47, 0xff}
	colYellow = color.RGBA{0xff, 0xc8, 0x2e, 0xff}
	colText   = color.RGBA{0xea, 0xf8, 0xff, 0xff}
	colDim    = color.RGBA{0x93, 0xb8, 0xcb, 0xff}
)

// gridStep is the distance of the grid's lines in pixels.
const gridStep = 40

// The fonts, each under the SIL Open Font License beside it (NOTICE).
var (
	//go:embed fonts/oxanium/Bold.ttf
	oxaniumBold []byte
	//go:embed fonts/oxanium/SemiBold.ttf
	oxaniumSemi []byte
	//go:embed fonts/inter/Regular.ttf
	interRegular []byte
	//go:embed fonts/inter/SemiBold.ttf
	interSemi []byte
	//go:embed fonts/jetbrainsmono/SemiBold.ttf
	monoSemi []byte
)

// look is a way of writing: a font, the space added after each letter as a part of the size, and whether it
// is written in capitals.
type look struct {
	f     *opentype.Font
	track float64
	upper bool
}

var (
	lookName   = look{f: mustFont(oxaniumBold), track: 0.02}
	lookButton = look{f: mustFont(oxaniumSemi), track: 0.06, upper: true}
	lookKicker = look{f: mustFont(monoSemi), track: 0.12, upper: true}
	lookBody   = look{f: mustFont(interRegular)}
	lookStrong = look{f: mustFont(interSemi)}

	// fallback draws what one of the fonts has no letter for.
	fallback = mustFont(goregular.TTF)

	faces  = map[faceKey]font.Face{}
	glyphs sfnt.Buffer
)

type faceKey struct {
	f    *opentype.Font
	size float64
}

func mustFont(ttf []byte) *opentype.Font {
	f, err := opentype.Parse(ttf)
	if err != nil {
		panic(err)
	}
	return f
}

type canvas struct {
	img  *image.RGBA
	u    float64 // one unit is a 480th of the height
	w, h float64 // in units
	lang int
	hits []Hit

	// For the tests: what was written, the smallest size it was written in, and each button's kind by its
	// label. Nothing of it is kept unless a test makes kinds.
	kinds map[string]kind
	said  []string
	least float64
}

// background draws what everything else lies on.
func background(img *image.RGBA) {
	draw.Draw(img, img.Rect, image.NewUniform(colBack), image.Point{}, draw.Src)
	line := image.NewUniform(faint(colCyan, 0.045))
	for x := img.Rect.Min.X; x < img.Rect.Max.X; x += gridStep {
		draw.Draw(img, image.Rect(x, img.Rect.Min.Y, x+1, img.Rect.Max.Y), line, image.Point{}, draw.Over)
	}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y += gridStep {
		draw.Draw(img, image.Rect(img.Rect.Min.X, y, img.Rect.Max.X, y+1), line, image.Point{}, draw.Over)
	}
}

// faint is c at a part of its strength, for drawing over what is there.
func faint(c color.RGBA, a float64) color.NRGBA {
	return color.NRGBA{c.R, c.G, c.B, uint8(math.Round(255 * a))}
}

func (c *canvas) rect(x, y, w, h float64) image.Rectangle {
	return image.Rect(int(x*c.u), int(y*c.u), int((x+w)*c.u), int((y+h)*c.u))
}

func (c *canvas) fill(r image.Rectangle, col color.Color) {
	draw.Draw(c.img, r, image.NewUniform(col), image.Point{}, draw.Over)
}

// hair is the width of a thin line.
func (c *canvas) hair() int { return max(1, int(c.u)) }

// frame is a square panel: a tint that fades downward inside a thin line.
func (c *canvas) frame(x, y, w, h float64, tint, line color.RGBA, strength float64) {
	r := c.rect(x, y, w, h)
	for py := r.Min.Y; py < r.Max.Y; py++ {
		a := 0.075 - 0.055*float64(py-r.Min.Y)/float64(max(1, r.Dy()))
		c.fill(image.Rect(r.Min.X, py, r.Max.X, py+1), faint(tint, a))
	}
	c.border(r, faint(line, strength), c.hair())
}

// border is a line n pixels wide around r, inside it.
func (c *canvas) border(r image.Rectangle, col color.Color, n int) {
	c.fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+n), col)
	c.fill(image.Rect(r.Min.X, r.Max.Y-n, r.Max.X, r.Max.Y), col)
	c.fill(image.Rect(r.Min.X, r.Min.Y+n, r.Min.X+n, r.Max.Y-n), col)
	c.fill(image.Rect(r.Max.X-n, r.Min.Y+n, r.Max.X, r.Max.Y-n), col)
}

// corner is the small bright angle at a panel's lower right.
func (c *canvas) corner(x, y, w, h float64) {
	r := c.rect(x, y, w, h)
	n, long := 2*c.hair(), int(14*c.u)
	c.fill(image.Rect(r.Max.X-long, r.Max.Y-n, r.Max.X, r.Max.Y), colCyan)
	c.fill(image.Rect(r.Max.X-n, r.Max.Y-long, r.Max.X, r.Max.Y), colCyan)
}

func (c *canvas) face(f *opentype.Font, size float64) font.Face {
	k := faceKey{f, math.Round(size * c.u)}
	if have, ok := faces[k]; ok {
		return have
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: k.size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	faces[k] = face
	return face
}

// faceFor is the face r is drawn with in a look.
func (c *canvas) faceFor(lk look, size float64, r rune) font.Face {
	if i, err := lk.f.GlyphIndex(&glyphs, r); err != nil || i == 0 {
		return c.face(fallback, size)
	}
	return c.face(lk.f, size)
}

// walk goes along a line of writing and returns its width in pixels; draw is called for each letter with
// its place.
func (c *canvas) walk(lk look, size float64, s string, draw func(face font.Face, at fixed.Int26_6, r rune)) fixed.Int26_6 {
	if lk.upper {
		s = strings.ToUpper(s)
	}
	track := fixed.Int26_6(lk.track * math.Round(size*c.u) * 64)
	var at fixed.Int26_6
	for i, r := range s {
		face := c.faceFor(lk, size, r)
		if i > 0 {
			at += track
		}
		if draw != nil {
			draw(face, at, r)
		}
		advance, _ := face.GlyphAdvance(r)
		at += advance
	}
	return at
}

// width is how wide s is in units.
func (c *canvas) width(lk look, size float64, s string) float64 {
	return float64(c.walk(lk, size, s, nil).Ceil()) / c.u
}

// text writes one line with its baseline at y, from x, or around x with center.
func (c *canvas) text(lk look, size, x, y float64, col color.RGBA, s string, center bool) {
	if c.kinds != nil {
		c.said = append(c.said, s)
		if c.least == 0 || size < c.least {
			c.least = size
		}
	}
	if center {
		x -= c.width(lk, size, s) / 2
	}
	src, dot := image.NewUniform(col), fixed.P(int(x*c.u), int(y*c.u))
	c.walk(lk, size, s, func(face font.Face, at fixed.Int26_6, r rune) {
		d := font.Drawer{Dst: c.img, Src: src, Face: face, Dot: fixed.Point26_6{X: dot.X + at, Y: dot.Y}}
		d.DrawString(string(r))
	})
}

// lines breaks s into lines no wider than w; a word longer than that is cut where it has to be.
func (c *canvas) lines(lk look, size, w float64, s string) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && c.width(lk, size, line+" "+word) > w {
			out, line = append(out, line), ""
		}
		if line != "" {
			line += " "
		}
		line += word
		for c.width(lk, size, line) > w && utf8.RuneCountInString(line) > 1 {
			cut := len(line)
			for cut > 0 && c.width(lk, size, line[:cut]) > w {
				_, n := utf8.DecodeLastRuneInString(line[:cut])
				cut -= n
			}
			if cut == 0 {
				break
			}
			out, line = append(out, line[:cut]), line[cut:]
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// para writes wrapped text, at most most lines, and returns the baseline after it.
func (c *canvas) para(lk look, size, x, y, w float64, col color.RGBA, s string, most int, center bool) float64 {
	lines := c.lines(lk, size, w, s)
	if most > 0 && len(lines) > most {
		lines = lines[:most]
		lines[most-1] += " …"
	}
	for _, l := range lines {
		at := x
		if center {
			at = x + w/2
		}
		c.text(lk, size, at, y, col, l, center)
		y += size * 1.3
	}
	return y
}
