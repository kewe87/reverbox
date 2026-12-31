//go:build linux && !dot && !spot && !panel

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/rescue/panel"
)

// The screen starts in the language the device is set to, read from the file the daemon writes.
func TestScreenLanguage(t *testing.T) {
	data := t.TempDir()
	is := func(asked string, want int, chosen bool) bool {
		lang, c := screenLanguage(asked, data)
		return lang == want && c == chosen
	}
	if !is("", panel.English, false) {
		t.Error("without a saved file")
	}
	dir := filepath.Join(data, "misc", "techo5")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(body []byte) {
		if err := os.WriteFile(filepath.Join(dir, "state.json"), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// What the daemon itself writes, so that a renamed setting is noticed here.
	var c config.Config
	c.Screen.Language = "de"
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	save(b)
	if !is("", panel.German, true) {
		t.Errorf("a device set to German: %s", b)
	}
	if !is("en", panel.English, true) {
		t.Error("what is asked for goes first")
	}
	for _, body := range []string{`{"screen":{"language":"fr"}}`, `{"screen":{}}`, `{`} {
		save([]byte(body))
		if !is("", panel.English, false) {
			t.Errorf("%s: not English", body)
		}
	}
}
