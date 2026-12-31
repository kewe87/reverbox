//go:build !dot && !spot && !panel

package display

import (
	"bytes"
	"encoding/json"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/brand"
	"github.com/HuskerMinion/techo5/echod/internal/lib/skinpack"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

var jarvisSizes = []image.Point{{X: 960, Y: 480}, {X: 1280, Y: 800}}

// newJarvisDevice puts a store of the test's own in place, set as a new device's is.
func newJarvisDevice(t *testing.T) {
	t.Helper()
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "settings.json")))
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
}

// The built-in skin parses without a warning, its picture covers both Shows, and it is the look a new
// device's setting names.
func TestTheJarvisSkinLoads(t *testing.T) {
	pack, warnings, err := loadSkinPackFromFS(embeddedSkinPacks, skinJarvis, skinpack.Options{KnownFont: skinKnownFont})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("parse: %v, warnings %q", err, warnings)
	}
	for _, size := range jarvisSizes {
		bg := skinBgImage(pack, size.X, size.Y)
		if bg == nil || bg.Rect.Size() != size {
			t.Errorf("%v: no background picture of that size", size)
		}
	}
	newJarvisDevice(t)
	if skin() != skinJarvis {
		t.Errorf("a new device wears %q, want %q", skin(), skinJarvis)
	}
	if v := turnStyleValue(); v != turnJarvis {
		t.Errorf("a new device's turn screen is %q, want %q", v, turnJarvis)
	}
}

// Every text color of the skin reaches the pack check's 4.5:1: the check takes it as it is, and takes
// it no longer with a text color put near the ground's.
func TestTheJarvisSkinIsReadable(t *testing.T) {
	manifest, err := embeddedSkinPacks.ReadFile("skinpacks/jarvis.json")
	if err != nil {
		t.Fatal(err)
	}
	files, err := loadSkinPackFiles(embeddedSkinPacks, skinJarvis)
	if err != nil {
		t.Fatal(err)
	}
	opt := skinpack.Options{KnownFont: skinKnownFont}
	if _, w, err := skinpack.Parse(manifest, files, opt); err != nil || len(w) != 0 {
		t.Fatalf("as shipped: %v %q", err, w)
	}
	for _, role := range []string{"text", "dim", "accent"} {
		var m map[string]any
		if err := json.Unmarshal(manifest, &m); err != nil {
			t.Fatal(err)
		}
		m["colors"].(map[string]any)[role] = "#1f3d4d"
		low, _ := json.Marshal(m)
		if _, w, err := skinpack.Parse(low, files, opt); err == nil && len(w) == 0 {
			t.Errorf("%s at #1f3d4d passes the check", role)
		}
	}
}

// The Jarvis turn screen draws every phase on both Shows, and says nothing of the request: no words,
// and for a heading only the phase's name.
func TestTheJarvisTurnScreen(t *testing.T) {
	tf := builtinTurnFrames(turnJarvis)
	if !tf.Pack.WordsNone() {
		t.Error("the look shows the words of the turn")
	}
	for name, h := range tf.Pack.Heading.Phases {
		if h.Text != "" || !h.PhaseName {
			t.Errorf("%s: heading %q, want the phase's name", name, h.Text)
		}
	}
	v := addonTurnPack(turnJarvis)
	if v == nil {
		t.Fatal("no built-in pack")
	}
	// A failed turn is not headed "Replying": the line saying it failed stands alone.
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, showWide, showHigh)))
	s := scene{phase: "lingering", failed: "no answer", eq: &eqView{}}
	for _, l := range r.packTurnWords(s, &v.pack, showHigh, showWide) {
		if l.text == tr("turn_phase_replying") {
			t.Error("a failed turn is headed Replying")
		}
	}
	for _, screen := range []string{"show5", "show8"} {
		out, err := RenderTurnPack(screen, tf)
		if err != nil {
			t.Fatal(screen, err)
		}
		for _, phase := range addonapi.TurnPhases {
			img := out[phase]
			if img == nil {
				t.Errorf("%s: %s not drawn", screen, phase)
				continue
			}
			lit := 0
			for y := img.Rect.Dy() / 4; y < img.Rect.Dy()/2; y++ {
				for x := img.Rect.Dx() / 4; x < img.Rect.Dx()*3/4; x++ {
					if c := img.RGBAAt(x, y); int(c.G)+int(c.B) > 200 {
						lit++
					}
				}
			}
			if lit < 200 {
				t.Errorf("%s: %s: only %d lit pixels where the ring is", screen, phase, lit)
			}
		}
	}
}

// Only the Jarvis skin has a start picture of its own; it turns, and the mark stays with every other.
func TestTheJarvisStartPicture(t *testing.T) {
	newJarvisDevice(t)
	for _, size := range jarvisSizes {
		a := image.NewRGBA(image.Rectangle{Max: size})
		b := image.NewRGBA(image.Rectangle{Max: size})
		if !drawSkinStart(a, 0) || !drawSkinStart(b, 400*time.Millisecond) {
			t.Fatalf("%v: no start picture", size)
		}
		if bytes.Equal(a.Pix, b.Pix) {
			t.Errorf("%v: the ring stands still", size)
		}
		still := image.NewRGBA(image.Rectangle{Max: size})
		BootStill(still)
		// A brand with a still picture of its own (brandStill) shows that instead.
		if brand.Name == "TECHO5" && !bytes.Equal(a.Pix, still.Pix) {
			t.Errorf("%v: the still picture is not the first frame", size)
		}
	}
	if err := config.Set().Screen().Skin(""); err != nil {
		t.Fatal(err)
	}
	if drawSkinStart(image.NewRGBA(image.Rect(0, 0, 960, 480)), 0) {
		t.Error("None has a start picture of its own")
	}
}
