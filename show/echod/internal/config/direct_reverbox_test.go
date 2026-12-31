//go:build reverbox

package config

import (
	"path/filepath"
	"testing"
)

// directShipped is what the edition itself has: read before the tests' rig changes it.
var directShipped = DirectBuilt

// The shared settings' tests cover the direct pipeline and realtime voice as the original has them.
func init() { DirectBuilt = true }

// What a build with them saved does not stand in the way here, and is kept.
func TestSavedRealtimeAndDirectDoNotStandInTheWay(t *testing.T) {
	DirectBuilt = directShipped
	t.Cleanup(func() { DirectBuilt = true })
	if DirectBuilt {
		t.Fatal("the edition has the direct pipeline")
	}
	Use(filepath.Join(t.TempDir(), "state.json"))
	for _, err := range []error{
		Set().Wake(0).ID("okay_nabu"),
		Set().Wake(0).Realtime(true),
		Set().Brain().Set(Brain{Mode: BrainDirect, STT: "stt.invalid:1", TTS: "tts.invalid:1", LLM: "http://llm.invalid"}),
		Set().Wake(0).CallContact("kitchen"),
		Set().Wake(0).CallContact(""),
		Set().Wake(0).Talk("chat"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := Get()
	if got.Brain.Direct() {
		t.Error("the direct pipeline is chosen")
	}
	if !got.Wake.Words[0].Realtime || got.Brain.Mode != BrainDirect {
		t.Error("the saved settings were changed")
	}
}
