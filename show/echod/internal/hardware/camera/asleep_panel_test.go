//go:build panel

package camera

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// An app's camera is refused while the device is asleep, and its switch stays as it was.
func TestSleepRefusesThePanelCamera(t *testing.T) {
	restore := config.UseWithRestore(filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(restore)
	for _, err := range []error{
		config.Set().CamStream().On(true),
		config.Set().Presence().SleepSensor("binary_sensor.sleep"),
		config.Set().Presence().Asleep(true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (&Camera{}).Acquire(); !errors.Is(err, ErrOff) {
		t.Errorf("Acquire while asleep: %v, want ErrOff", err)
	}
	if HeldOff() == "" {
		t.Error("not said to be held off")
	}
	if !config.Get().CamStream.On {
		t.Error("the switch was changed")
	}
}
