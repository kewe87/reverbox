//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The welcome card's lines stay clear of the hint at its foot and of each other, measured by the ink,
// in every screen language on both Shows' panels, with a microphone to speak to and without.
func TestTheWelcomeLinesClearTheHint(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	previewFont(t)
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	was := hasMicrophone
	t.Cleanup(func() { hasMicrophone = was })
	for _, lang := range firstRunLanguages {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		for _, panel := range showPanels() {
			r := newRenderer(image.NewRGBA(image.Rect(0, 0, panel.wide, panel.high)))
			r.useFont()
			if lang == "ja" && !drawsJapanese(r) {
				continue
			}
			for _, mic := range []bool{true, false} {
				hasMicrophone = func() bool { return mic }
				welcomeClear(t, r, panel.name+" "+lang)
			}
		}
	}
}

// welcomeClear checks the welcome card's lines as r lays them out against the hint under them.
func welcomeClear(t *testing.T, r *renderer, at string) {
	t.Helper()
	placed := r.welcomeText(welcomeLines())
	for _, hint := range []string{tr("firstrun_tap_to_begin"), tr("firstrun_tap_to_finish")} {
		ink, _ := font.BoundString(r.body, hint)
		top := r.h - r.s(78) + ink.Min.Y.Floor()
		for i, l := range placed {
			b, _ := font.BoundString(l.face, l.text)
			if bottom := l.y + b.Max.Y.Ceil(); bottom >= top {
				t.Errorf("%s: %q reaches %d, the hint starts at %d", at, l.text, bottom, top)
			}
			if i > 0 && l.y+b.Min.Y.Floor() < placed[i-1].y {
				t.Errorf("%s: %q runs into the line above", at, l.text)
			}
		}
	}
}
