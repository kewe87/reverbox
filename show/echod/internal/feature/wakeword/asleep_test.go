package wakeword

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Somebody speaking to a sleeping device is answered: the wake tone stays.
func TestAsleepKeepsTheWakeTone(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "config.json"))
	if err := config.Set().Wake(0).Tone(config.ToneChirp); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if !Tones(0, false) || !Tones(0, true) {
		t.Error("asleep, the wake tone is gone")
	}
}
