//go:build dot

package emptyroom

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The sensor from Home Assistant: an entity ID or nothing.
func TestSensorFromHomeAssistant(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	g := newRig()
	g.r.sensor.OnCommand(" Binary_Sensor.Office ")
	if got := config.Get().Presence.Sensor; got != "binary_sensor.office" {
		t.Fatalf("sensor saved as %q", got)
	}
	g.r.sensor.OnCommand("not an entity")
	if got := config.Get().Presence.Sensor; got != "binary_sensor.office" || g.r.sensor.Get() != got {
		t.Fatalf("after nonsense: saved %q, shown %q", got, g.r.sensor.Get())
	}
	g.r.sensor.OnCommand("")
	if got := config.Get().Presence.Sensor; got != "" {
		t.Fatalf("cleared, and still %q", got)
	}
}
