package announce

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// Asleep, an announcement is shown and not heard; awake again, it chimes.
func TestAnnouncementAsleepIsShownNotHeard(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	chimed := make(chan struct{}, 2)
	old := chimeAnnounce
	t.Cleanup(func() { chimeAnnounce = old })
	chimeAnnounce = func(*speaker.Player) { chimed <- struct{}{} }

	if err := config.Set().Presence().SleepSensor("binary_sensor.sleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	f := &Feature{}
	f.show(Message{From: "Kitchen", Voice: make([]int16, 1)})
	if f.last.From != "Kitchen" {
		t.Error("asleep, the announcement was not put up")
	}
	select {
	case <-chimed:
		t.Fatal("asleep, the announcement chimed")
	case <-time.After(500 * time.Millisecond):
	}

	if err := config.Set().Presence().Asleep(false); err != nil {
		t.Fatal(err)
	}
	old2 := playVoiceClip
	t.Cleanup(func() { playVoiceClip = old2 })
	played := make(chan struct{}, 1)
	playVoiceClip = func(*speaker.Player, []int16) { played <- struct{}{} }
	f.show(Message{From: "Kitchen", Voice: make([]int16, 1)})
	for _, c := range []chan struct{}{chimed, played} {
		select {
		case <-c:
		case <-time.After(10 * time.Second):
			t.Fatal("awake, the announcement was not heard")
		}
	}
}
