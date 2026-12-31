package config

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// Asleep hushes what the device starts by itself, and is not quiet hours: what answers somebody goes
// by those alone.
func TestHushedIsQuietHoursOrAsleep(t *testing.T) {
	Use(filepath.Join(t.TempDir(), "config.json"))
	check := func(when string, quiet, hushed bool) {
		t.Helper()
		if Quiet() != quiet || Hushed() != hushed {
			t.Errorf("%s: quiet %v, hushed %v; want %v, %v", when, Quiet(), Hushed(), quiet, hushed)
		}
	}
	check("awake", false, false)

	if err := Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	check("asleep", false, true)
	if err := Set().Presence().SleepSensor(""); err != nil {
		t.Fatal(err)
	}
	check("the sensor cleared", false, false)

	h := time.Now().Hour()
	if err := Set().Speaker().QuietHours(fmt.Sprintf("%d-%d", (h+23)%24, (h+2)%24)); err != nil {
		t.Fatal(err)
	}
	check("quiet hours", true, true)
}
