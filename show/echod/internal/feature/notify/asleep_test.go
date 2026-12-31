package notify

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Asleep, a notification comes up without its chime, night or not.
func TestNotificationAsleepIsHushed(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	nightMu.Lock()
	saved := nightFn
	nightMu.Unlock()
	t.Cleanup(func() { SetNight(saved) })
	SetNight(func(time.Time) bool { return false })

	if hushedNow() {
		t.Fatal("hushed, awake by day")
	}
	if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if !hushedNow() {
		t.Error("asleep, not hushed")
	}
}
