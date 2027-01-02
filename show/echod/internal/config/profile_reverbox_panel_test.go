//go:build reverbox && panel

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A panel set up before this edition takes its look and listens only with the screen on, once, and
// keeps everything else; what is chosen afterwards stays, and a look chosen before does too.
func TestAPanelSetUpTakesTheLookOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() (*Store, Config) {
		t.Helper()
		st, err := loadDevice(path)
		if err != nil {
			t.Fatal(err)
		}
		return st, st.Get()
	}

	write(`{"home":{"weather":"weather.kept"},"screen":{"home_view_keeps":true},"microphone":{"only_screen_on":true}}`)
	_, c := load()
	if c.Screen.Skin != "jarvis" || c.Screen.TurnStyle != "jarvis" {
		t.Errorf("skin %q, turn screen %q, want jarvis", c.Screen.Skin, c.Screen.TurnStyle)
	}
	if c.Home.Weather != "weather.kept" || !c.Screen.HomeViewKeeps || !c.Microphone.OnlyScreenOn || c.Screen.HomeView != "" {
		t.Errorf("its own settings changed: %q %v %v %q", c.Home.Weather, c.Screen.HomeViewKeeps, c.Microphone.OnlyScreenOn, c.Screen.HomeView)
	}

	write(`{"screen":{"skin":"lcars","turn_style":"classic"}}`)
	if _, c = load(); c.Screen.Skin != "lcars" || c.Screen.TurnStyle != "classic" || !c.Microphone.OnlyScreenOn {
		t.Errorf("a chosen look: skin %q, turn screen %q, only screen on %v", c.Screen.Skin, c.Screen.TurnStyle, c.Microphone.OnlyScreenOn)
	}

	write(`{"profile":{"edition_adopted":true},"microphone":{"only_screen_on":false}}`)
	if _, c = load(); c.Screen.Skin != "" || c.Screen.TurnStyle != "" || c.Microphone.OnlyScreenOn {
		t.Errorf("once taken: skin %q, turn screen %q, only screen on %v, want what was chosen", c.Screen.Skin, c.Screen.TurnStyle, c.Microphone.OnlyScreenOn)
	}
}

func TestANewPanelLeavesTheScreenToItsPage(t *testing.T) {
	st, err := loadDevice(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c := st.Get(); !c.Screen.HomeViewKeeps || !c.Profile.EditionAdopted || !c.Microphone.OnlyScreenOn {
		t.Errorf("new panel: keeps %v, adopted %v, only screen on %v", c.Screen.HomeViewKeeps, c.Profile.EditionAdopted, c.Microphone.OnlyScreenOn)
	}
}
