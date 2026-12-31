package addonhost

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Asleep, add-ons make no sound of their own, as in quiet hours.
func TestAddonsAreQuietAsleep(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	d := &device{}
	if d.Quiet() || panelQuiet() {
		t.Fatal("quiet, awake")
	}
	if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if !d.Quiet() || !panelQuiet() {
		t.Errorf("asleep: add-on sounds %v, panel audio %v; want both quiet", !d.Quiet(), !panelQuiet())
	}
}
