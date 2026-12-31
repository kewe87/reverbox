//go:build !dot

package camera

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The camera's web pages are shut while the device is asleep, and Camera web access stays as it was.
func TestSleepShutsTheWebPages(t *testing.T) {
	restore := config.UseWithRestore(filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(restore)
	was := cameraThere
	t.Cleanup(func() { cameraThere = was })
	cameraThere = func() bool { return true }
	for _, err := range []error{
		config.Set().Security().Camera(true),
		config.Set().Presence().SleepSensor("binary_sensor.sleep"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !cameraOpen() {
		t.Fatal("the camera pages are shut while awake")
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if cameraOpen() {
		t.Error("the camera pages are open while asleep")
	}
	if !config.Get().Security.Camera {
		t.Error("the switch was changed")
	}
}
