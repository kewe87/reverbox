//go:build !dot

package talkback

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Talk through a camera is not offered while asleep, a running talk ends, and the switch stays.
func TestSleepEndsTalkThrough(t *testing.T) {
	setUp(t, nil)
	if !Offered(door) {
		t.Fatal("not offered while awake")
	}
	for _, err := range []error{
		config.Set().Presence().SleepSensor("binary_sensor.sleep"),
		config.Set().Presence().Asleep(true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if Offered(door) {
		t.Error("offered while asleep")
	}
	if why := shared.over(door); why != "the device is asleep" {
		t.Errorf("a running talk: %q", why)
	}
	if !config.Get().Security.TalkBack {
		t.Error("the switch was changed")
	}
}
