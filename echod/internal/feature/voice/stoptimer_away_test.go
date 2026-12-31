package voice

import (
	"context"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
)

// A device with no screen stops a ring with its button or the stop word, and both work for a timer of
// Home Assistant's that ran out with Home Assistant gone.
func TestATimerRingingWithoutHomeAssistantIsStoppedByButtonAndStopWord(t *testing.T) {
	for _, c := range []struct {
		name string
		stop func(v *Voice)
	}{
		{"action button", func(v *Voice) { v.Action() }},
		{"stop word", func(v *Voice) { v.Interrupt() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, _, _ := stopRoom(t, false)
			ts := timer.Get()
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); _ = ts.Run(ctx) }()
			t.Cleanup(func() { ts.Stop(); ts.Forget(); cancel(); <-done })

			ts.Event(esphome.TimerEvent{
				Type:         api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_STARTED,
				TimerID:      "away-" + c.name,
				Name:         "kettle",
				TotalSeconds: 1,
				SecondsLeft:  1,
				IsActive:     true,
			})
			ts.Away()

			waitFor := func(what string, ok func() bool) {
				t.Helper()
				for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatal(what)
					}
				}
			}
			waitFor("never rang", func() bool { return ts.Ringing() && ring.IsSounding() })
			c.stop(v)
			waitFor("still ringing", func() bool { return !ts.Ringing() && !ring.IsSounding() })
		})
	}
}
