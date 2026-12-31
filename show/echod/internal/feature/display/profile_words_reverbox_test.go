//go:build reverbox && !dot && !spot && !panel

package display

import (
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// outOfSight are, in each screen language, words for what a new device of the edition keeps out of sight
// or does not carry: radio, themes, dashboards, photos, weather and Cast.
var outOfSight = map[string][]string{
	"":            {"radio", "theme", "dashboard", "photo", "weather", "cast"},
	"ca":          {"ràdio", "tema", "temes", "tauler", "foto", "el temps", "i temps", "cast"},
	"ca-valencia": {"ràdio", "tema", "temes", "tauler", "foto", "el temps", "i temps", "cast"},
	"de":          {"radio", "design", "dashboard", "foto", "wetter", "cast"},
	"es":          {"radio", "tema", "panel", "foto", "tiempo", "cast"},
	"fr":          {"radio", "thème", "tableau", "photo", "météo", "cast"},
	"gl":          {"radio", "tema", "panel", "taboleiro", "foto", "tempo,", "e tempo", "cast"},
	"it":          {"radio", "tema", "temi", "dashboard", "plance", "foto", "meteo", "cast"},
	"ja":          {"ラジオ", "テーマ", "ダッシュボード", "写真", "天気", "cast"},
	"nl":          {"radio", "thema", "dashboard", "foto", "het weer", "en weer", "cast"},
	"pl":          {"radio", "motyw", "pulpit", "zdjęc", "pogod", "cast"},
	"ro":          {"radio", "teme", "temă", "panou", "fotograf", "vreme", "cast"},
	"tr":          {"radyo", "tema", "pano", "fotoğraf", "hava", "cast"},
}

func TestProfileWordsLeaveOutWhatIsOutOfSight(t *testing.T) {
	profileDevice(t)
	// A new device, which has no weather on its screen.
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	was := hasMicrophone
	t.Cleanup(func() { hasMicrophone = was })
	for _, lang := range firstRunLanguages {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		words, ok := outOfSight[lang]
		if !ok {
			t.Fatalf("no words for %q", lang)
		}
		var said []string
		for _, mic := range []bool{true, false} {
			hasMicrophone = func() bool { return mic }
			said = append(said, welcomeLines()...)
		}
		said = append(said, profileSaid("firstrun_wifi_needed", tr("firstrun_wifi_needed")),
			profileSaid("firstrun_home_alone", tr("firstrun_home_alone")))
		for _, c := range []category{catDisplay, catConnections, catGeneral} {
			said = append(said, categoryCard(sheetView{st: settings{cat: c}}).blurb)
		}
		for _, line := range said {
			for _, word := range words {
				if strings.Contains(strings.ToLower(line), word) {
					t.Errorf("%q: %q names %q", lang, line, word)
				}
			}
		}
	}
}

// First run's cards wear the Jarvis skin's ground right to the edges, and their words stay clear.
func TestProfileWelcomeInTheJarvisSkin(t *testing.T) {
	profileDevice(t)
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "settings.json")))
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	// The palette is the package's: the tests after this one find it as it was.
	was := theme{colors: [roles]color.RGBA{walnut, amber, cream, dim, ember}}
	t.Cleanup(func() {
		walnut, amber, cream, dim, ember = was.colors[roleGround], was.colors[roleAccent], was.colors[roleText], was.colors[roleDim], was.colors[roleRules]
	})
	for _, lang := range firstRunLanguages {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		for _, panel := range showPanels()[:2] {
			for _, v := range []firstRunView{{step: frHello}, {step: frWifi, number: 2, of: 8}} {
				img := image.NewRGBA(image.Rect(0, 0, panel.wide, panel.high))
				r := newRenderer(img)
				r.firstRun(scene{now: time.Unix(0, 0)}, v)
				if a := img.RGBAAt(2, 2).A; a != 0xff {
					t.Errorf("%s %s %s: nothing is drawn outside the card", panel.name, lang, v.step)
				}
				// The ground of skinpacks/jarvis.json.
				if (walnut != color.RGBA{0x05, 0x08, 0x0c, 0xff}) {
					t.Errorf("%s %s %s: the ground is %v", panel.name, lang, v.step, walnut)
				}
				if lang != "ja" || drawsJapanese(r) {
					welcomeClear(t, r, panel.name+" "+lang+" jarvis")
				}
			}
		}
	}
}
