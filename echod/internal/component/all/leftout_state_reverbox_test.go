//go:build reverbox

package all

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// oldState is a state.json as a build that carried everything left out here wrote it.
const oldState = `{
  "wake": {"words": [{"id": "okay_nabu", "threshold": 0.5, "realtime": true}]},
  "brain": {"mode": "direct", "stt": "stt.invalid:1", "tts": "tts.invalid:1", "llm": "http://llm.invalid", "key": "k1"},
  "realtime": {"provider": "openai", "key": "k2", "mcp_token": "t1", "daily_minutes": 7},
  "music_assistant": {"url": "http://ma.invalid:8095", "token": "t2", "source": "library"},
  "streaming": {"spotify": true, "spotify_bitrate": 320, "spotify_normalize": true},
  "cast": {"enabled": true, "key": "k3"},
  "snapcast": {"enabled": true, "server": "snap.invalid:1704"},
  "tailscale": {"on": true, "control_url": "https://hs.invalid"},
  "netbird": {"on": true},
  "remote": {"on": true, "secret": "s1"},
  "share": {"on": true, "links": {"speaker": ["kitchen"]}, "keep": ["screen"]},
  "deck": {"cols": 4, "rows": 3},
  "tessera": {"on": true, "grid": "4x3"},
  "dashboard": {"mode": "tessera", "path": "/lovelace"},
  "wall_clock": {"enabled": true, "address": "00:11:22:33:44:55"},
  "clock_display": {"off": true, "brightness": 40, "adaptive_off": true},
  "security": {"ssh": false, "camera_web": false, "screen_web": false, "baby": true, "baby_key": "b1", "baby_light": "warm"}
}`

// The settings of what is left out load, stay through the device being put back as it was left and
// through a save, so they hold again on a build that carries the parts.
func TestSettingsOfLeftOutPartsAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(oldState), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(config.UseWithRestore(path))
	if err := config.LoadError(); err != nil {
		t.Fatal(err)
	}
	component.Default().Restore(config.Get())
	if err := config.Set().AwayHelp(false); err != nil {
		t.Fatal(err)
	}

	read := func(b []byte) map[string]any {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := read(saved)
	if wake, _ := got["wake"].(map[string]any); wake["no_away_help"] != true {
		t.Fatalf("the change was not saved: %s", saved)
	}
	for section, was := range read([]byte(oldState)) {
		if section == "wake" {
			words, _ := got["wake"].(map[string]any)["words"].([]any)
			if len(words) == 0 || words[0].(map[string]any)["realtime"] != true {
				t.Errorf("the wake word saved for realtime voice is %v", words)
			}
			continue
		}
		now, _ := got[section].(map[string]any)
		for key, v := range was.(map[string]any) {
			if !reflect.DeepEqual(now[key], v) {
				t.Errorf("%s.%s is %v, was %v", section, key, now[key], v)
			}
		}
	}
}
