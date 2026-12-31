//go:build !dot && !spot

package display

import (
	"os"
	"strings"
	"testing"
)

// The empty room's mute stands nowhere on a Show's screen (feature/emptyroom), so what the screen draws
// goes by the mute somebody chose (mute.MutedByUser), never by whether the microphones are cut.
func TestTheScreenSaysOnlySomebodysMute(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		// The Spot's screen tells the room's mute apart in its own way (roundScene.roomMuted).
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_spot.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "mute.Get().Muted()") {
			t.Errorf("%s reads mute.Get().Muted(), which counts the empty room's mute", name)
		}
	}
}
