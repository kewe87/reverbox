//go:build reverbox && !dot && !spot && !panel

package display

import (
	"image"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The screen's settings in the Reverbox edition.

func rowsOf(cat category) (ids []string, kinds []controlKind) {
	for _, r := range categoryCard(sheetView{st: settings{cat: cat}}).rows {
		ids, kinds = append(ids, r.id), append(kinds, r.kind)
	}
	return ids, kinds
}

func TestProfileRows(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	d := &Display{}
	hidden := []string{"theme", "font", "stylecycle", "slideshow", "lyrics", "weatherfx", "radarsrc", "dlna", "callbutton"}
	kept := []string{"brightness", "night", "skin", "alerts", "volume", "updates"}
	all := func() []string {
		var ids []string
		for _, cat := range []category{catDisplay, catSound, catConnections, catSecurity, catGeneral} {
			got, kinds := rowsOf(cat)
			ids = append(ids, got...)
			for i, k := range kinds {
				if k == ctlHeading && (i == len(kinds)-1 || kinds[i+1] == ctlHeading) {
					t.Errorf("category %d: a heading with no rows under it at %d", cat, i)
				}
			}
		}
		return ids
	}
	if err := config.Set().Home().Weather(config.WeatherOff); err != nil {
		t.Fatal(err)
	}
	ids := all()
	for _, id := range hidden {
		if slices.Contains(ids, id) {
			t.Errorf("%s is shown", id)
		}
	}
	for _, id := range kept {
		if !slices.Contains(ids, id) {
			t.Errorf("%s is not shown", id)
		}
	}
	if general, _ := rowsOf(catGeneral); len(general) == 0 || general[0] != showAllRow {
		t.Errorf("General does not begin with Show all settings: %v", general)
	}

	for _, on := range []bool{true, false} {
		if !d.profileTap(showAllRow) || config.Get().Profile.ShowAll != on {
			t.Fatalf("the tap did not set show all to %v", on)
		}
		ids := all()
		for _, id := range hidden {
			// The photo slideshow and the theme rows are the Show's own; all of these are its rows.
			if slices.Contains(ids, id) != on {
				t.Errorf("show all %v: %s shown = %v", on, id, !on)
			}
		}
		for _, id := range []string{"spotify", "baby", "remoteapi"} {
			if slices.Contains(ids, id) {
				t.Errorf("%s is shown, though not shipped", id)
			}
		}
	}

	// What the device uses stays.
	if err := config.Set().Home().Lyrics(true); err != nil {
		t.Fatal(err)
	}
	if ids := all(); !slices.Contains(ids, "lyrics") {
		t.Error("lyrics are on and their row is not shown")
	}
}

// A look somebody chose stays in sight.
func TestProfileKeepsWhatIsInUse(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	if !component.ProfileHides("looks") {
		t.Fatal("a new device shows the looks")
	}

	s := config.Screen{}
	for name, chosen := range map[string]config.Screen{
		"theme": {Theme: "Slate"}, "light theme": {LightTheme: "Paper"}, "theme mode": {ThemeMode: "auto"},
		"font": {Font: "Serif"}, "clock position": {ClockPosition: "bottom-left"}, "date color": {DateColor: "accent"},
		"chip size": {GlanceChipSize: "large"}, "chips with music": {GlanceWithMusic: "top"},
		"no swipe": {NoStyleSwipe: true}, "swipe order": {SwipeOrder: []string{"led"}},
		"swipe exclude": {SwipeExclude: []string{"led"}}, "style cycle": {StyleCycleOn: true},
		"world clocks": {WorldClocks: []string{"Europe/London"}},
	} {
		c := config.Get()
		c.Screen = chosen
		if i := slices.IndexFunc(component.ProfileList, func(g component.ProfileGroup) bool { return g.Name == "looks" }); !component.ProfileList[i].InUse(c) {
			t.Errorf("%s: not in use", name)
		}
	}
	c := config.Get()
	c.Screen = s
	c.Screen.Theme = config.DefaultTheme
	for _, g := range component.ProfileList {
		if g.Name == "looks" && g.InUse(c) {
			t.Error("the starting theme counts as a choice")
		}
	}
}

// The page saved as for the VPN only, with no VPN program in the image, stays closed, and the menu
// shows the switch that opens it again.
func TestProfileSetupPageWithoutVPN(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	if ids, _ := rowsOf(catSecurity); slices.Contains(ids, "setuptailnet") {
		t.Error("the switch is shown while it is off")
	}
	if err := config.Set().SetupPage().TailnetOnly(true); err != nil {
		t.Fatal(err)
	}
	ids, _ := rowsOf(catSecurity)
	if !slices.Contains(ids, "setuptailnet") {
		t.Fatalf("saved on and no switch to turn it off: %v", ids)
	}
	if row := setupTailnetOnlyRow(); !row.on || row.sub != tr("reverbox_setup_no_vpn") {
		t.Errorf("the switch: on %v, %q", row.on, row.sub)
	}
}

// Tap on the clock offers what is in sight, and what is saved.
func TestProfileClockTaps(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	mic := hasMicrophone
	hasMicrophone = func() bool { return true }
	t.Cleanup(func() { component.ProfileShowsAll, hasMicrophone = true, mic })
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	if got := clockTapOfferedLabels(); !slices.Equal(got, []string{"Assist", "Nothing"}) {
		t.Fatalf("a new device offers %v", got)
	}
	chooseClockTap(nil, 1)
	if got := config.Get().Screen.ClockTap; got != "nothing" || clockTapOfferedIndex() != 1 {
		t.Errorf("choosing Nothing saved %q, shown at %d", got, clockTapOfferedIndex())
	}
	if err := config.Set().Screen().ClockTap("deck"); err != nil {
		t.Fatal(err)
	}
	// The deck is not shipped: a saved choice of it reads as Assist, and is left as it was saved.
	if got := clockTapOfferedLabels(); !slices.Equal(got, []string{"Assist", "Nothing"}) || clockTapOfferedIndex() != 0 {
		t.Errorf("with the deck saved: %v at %d", got, clockTapOfferedIndex())
	}
	if got := config.Get().Screen.ClockTap; got != "deck" {
		t.Errorf("the saved choice became %q", got)
	}
}

// The value of a row beside a long line under its name is drawn whole, in every language.
func TestProfileValueReadsWhole(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	was := screenLang()
	t.Cleanup(func() { storeScreenLang(was) })
	for _, size := range [][2]int{{960, 480}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, size[0], size[1])))
		for _, l := range frLangs {
			storeScreenLang(l.Code)
			r.useFont()
			card := r.nextCard(r.w, r.h)
			fc := r.faces()
			for _, row := range []settingRow{
				{label: tr("home_assistant_link"), sub: tr("ui_add_the_device_in_home_assistant_to_encrypt_it"), kind: ctlValue, value: tr("ui_not_encrypted")},
				{label: tr("home_assistant_link"), sub: tr("encrypted_with_this_device_s_key"), kind: ctlValue, value: tr("ui_encrypted")},
				{label: tr("certificate_checks"), sub: tr("for_downloads_updates_always_check"), kind: ctlValue, value: tr("ui_certificate_checks_on")},
			} {
				_, _, end := r.rowWords(card, row, fc.label)
				if got := r.fit(fc.value, row.value, card.Max.X-r.s(26)-end-r.s(rowGap)); got != row.value {
					t.Errorf("%dx%d %s: %q reads %q", size[0], size[1], l.Code, row.value, got)
				}
			}
		}
	}
}
