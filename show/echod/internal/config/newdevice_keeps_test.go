//go:build !(reverbox && panel)

// The Reverbox edition's panel takes the look once instead (profile_reverbox_panel_test.go).

package config

import (
	"os"
	"path/filepath"
	"testing"
)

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
