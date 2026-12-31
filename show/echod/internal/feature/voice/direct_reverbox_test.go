//go:build reverbox

package voice

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// directShipped is what the edition itself has: read before the tests' rig changes it.
var directShipped = config.DirectBuilt

// Tests of the shared conversation use the direct pipeline as their rig.
func init() { config.DirectBuilt = true }

// A device saved by a build that answers without Home Assistant, direct pipeline and a realtime wake
// word, is answered by Home Assistant here, and the settings stay as they were.
func TestSavedDirectAndRealtimeAreAnsweredByHomeAssistant(t *testing.T) {
	config.DirectBuilt = directShipped
	t.Cleanup(func() { config.DirectBuilt = true })
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	for _, err := range []error{
		config.Set().Brain().Set(config.Brain{Mode: config.BrainDirect, STT: "stt.invalid:1", TTS: "tts.invalid:1", LLM: "http://llm.invalid"}),
		config.Set().Wake(0).Realtime(true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if config.Get().Brain.Direct() {
		t.Error("the direct pipeline is chosen")
	}
	c := &conversation{direct: newDirect(nil), realtime: newRealtime(nil)}
	for slot := range 2 {
		if _, ok := c.backendFor(slot).(ha); !ok {
			t.Errorf("wake word %d is answered by %s", slot, c.backendFor(slot).Name())
		}
	}
	if now := config.Get(); now.Brain.Mode != config.BrainDirect || !now.Wake.Words[0].Realtime {
		t.Error("the saved settings were changed")
	}
}
