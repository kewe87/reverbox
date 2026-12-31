package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A device with no settings file starts in the Jarvis look; Defaults, which every file is read over,
// does not.
func TestANewDeviceStartsInJarvis(t *testing.T) {
	st, err := loadDevice(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c := st.Get(); c.Screen.Skin != "jarvis" || c.Screen.TurnStyle != "jarvis" {
		t.Errorf("a new device has skin %q and turn screen %q, want jarvis", c.Screen.Skin, c.Screen.TurnStyle)
	}
	if d := Defaults(); d.Screen.Skin != "" || d.Screen.TurnStyle != "" {
		t.Errorf("Defaults carries skin %q and turn screen %q: every device already set up would get them", d.Screen.Skin, d.Screen.TurnStyle)
	}
}

// A device with a settings file keeps its look: none saved, None saved, or another.
func TestADeviceSetUpKeepsItsLook(t *testing.T) {
	for _, tc := range []struct{ name, file, skin, turn string }{
		{"no skin field", `{"screen":{}}`, "", ""},
		{"no screen at all", `{}`, "", ""},
		{"None", `{"screen":{"skin":"","turn_style":""}}`, "", ""},
		{"another", `{"screen":{"skin":"lcars","turn_style":"orb"}}`, "lcars", "orb"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := loadDevice(path)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if c := st.Get(); c.Screen.Skin != tc.skin || c.Screen.TurnStyle != tc.turn {
			t.Errorf("%s: skin %q and turn screen %q, want %q and %q", tc.name, c.Screen.Skin, c.Screen.TurnStyle, tc.skin, tc.turn)
		}
	}
}

// None chosen on a new device is still None at the next start.
func TestNoneChosenOnANewDeviceStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := loadDevice(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set().Screen().Skin(""); err != nil {
		t.Fatal(err)
	}
	if err := st.Set().Screen().TurnStyle(""); err != nil {
		t.Fatal(err)
	}
	again, err := loadDevice(path)
	if err != nil {
		t.Fatal(err)
	}
	if c := again.Get(); c.Screen.Skin != "" || c.Screen.TurnStyle != "" {
		t.Errorf("after a restart: skin %q and turn screen %q, want None", c.Screen.Skin, c.Screen.TurnStyle)
	}
}

// A reset for someone else is a new device again.
func TestForSomeoneElseStartsInJarvis(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"screen":{"skin":"lcars","turn_style":"orb"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := loadDevice(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	if c := st.Get(); c.Screen.Skin != "jarvis" || c.Screen.TurnStyle != "jarvis" {
		t.Errorf("after the reset: skin %q and turn screen %q, want jarvis", c.Screen.Skin, c.Screen.TurnStyle)
	}
}
