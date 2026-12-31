//go:build !dot && !spot

package display

import (
	"image"
	"testing"

	"golang.org/x/image/font"
)

// A card header's button that the line under the heading reaches under stands 8 pixels clear of it,
// and stays on the card.
func TestHeaderButtonClearsBlurb(t *testing.T) {
	const blurb = "Wecker auf diesem Gerät und wie sie klingen"
	for _, size := range [][2]int{{960, 480}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, size[0], size[1])))
		r.useFont()
		card := r.nextCard(r.w, r.h)
		fc := r.faces()
		ink, _ := font.BoundString(fc.sub, blurb)
		top := card.Min.Y + r.grownForText(r.s(72)) + ink.Min.Y.Floor()
		cy := r.headerButtonY(card, blurb, card.Min.X+r.rowIn()+1)
		if gap := top - (cy + r.s(20)); gap < 8 {
			t.Errorf("%v: %d pixels between the button and the line", size, gap)
		}
		if cy-r.s(20) < card.Min.Y {
			t.Errorf("%v: the button leaves the card", size)
		}
	}
}

// What a finger is aimed at on first run's language step and the drawer's tabs is 48 pixels or more,
// and the targets do not overlap.
func TestTouchTargets(t *testing.T) {
	for _, size := range [][2]int{{960, 480}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, size[0], size[1])))
		r.useFont()
		keys := r.frLangRects()
		for i, k := range keys {
			if k.Dy() < 48 || k.Dx() < 48 {
				t.Errorf("%v: language key %d is %v", size, i, k.Size())
			}
			for _, other := range keys[i+1:] {
				if k.Overlaps(other) {
					t.Errorf("%v: language keys overlap: %v %v", size, k, other)
				}
			}
		}

		r.drawer(scene{showDrawer: true})
		var tabs []image.Rectangle
		for _, z := range r.zones {
			if z.kind == zoneTab {
				tabs = append(tabs, z.r)
			}
		}
		if len(tabs) == 0 {
			t.Fatalf("%v: the drawer has no tabs", size)
		}
		for i, k := range tabs {
			if k.Dy() < 48 || k.Dx() < 48 {
				t.Errorf("%v: tab %d is %v to tap", size, i, k.Size())
			}
			for _, other := range tabs[i+1:] {
				if k.Overlaps(other) {
					t.Errorf("%v: tabs overlap: %v %v", size, k, other)
				}
			}
		}
	}
}
