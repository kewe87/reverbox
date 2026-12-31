package home

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// A device asleep asks for no camera's sound and reads no camera live, and both settings stay.
func TestSleepKeepsCameraSoundAndLivePicturesOff(t *testing.T) {
	restore := config.UseWithRestore(filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(restore)
	for _, err := range []error{
		config.Set().Home().CameraLive(true),
		config.Set().Presence().SleepSensor("binary_sensor.sleep"),
		config.Set().Presence().Asleep(true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	fake := fakeOverFor(t)
	f := &Feature{}
	f.startCameraSound("camera.front_door", fake.env())
	if len(fake.asked) != 0 || f.CameraSoundOn() {
		t.Errorf("asleep, and the sound was asked for: %v", fake.asked)
	}
	f.camSound = "camera.front_door"
	f.ToggleCameraSound()
	if len(fake.asked) != 0 {
		t.Errorf("asleep, and a tap asked for the sound: %v", fake.asked)
	}
	if liveAllowed() {
		t.Error("asleep, and a camera may be read live")
	}
	if _, _, _, ok := LiveRTSP("camera.front_door"); ok {
		t.Error("asleep, and a live picture address was given")
	}
	if got := soundSources("camera.front_door"); got != nil {
		t.Errorf("asleep, and %d ways to hear the camera", len(got))
	}
	if !CameraLive() {
		t.Error("the Live camera video setting was changed")
	}
}
