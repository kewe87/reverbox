//go:build !dot

package camstream

import (
	"context"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Going to sleep ends the stream and shuts the port (ONVIF with it), and waking opens it again with the
// switch as it was.
func TestSleepEndsTheStream(t *testing.T) {
	f, addr, pics, released := server(t)
	for _, err := range []error{
		config.Set().CamStream().On(true),
		config.Set().Presence().SleepSensor("binary_sensor.sleep"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !f.wanted() {
		t.Fatal("not wanted while awake")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = f.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	c := dial(t, addr, "viewer", "secret")
	if code := c.play(); code != 200 {
		t.Fatalf("PLAY: %d", code)
	}
	pics <- picture(64, 48)
	c.whole()
	page := f.pageGen
	listening := config.SleepChanged.Listeners()
	for deadline := time.Now().Add(5 * time.Second); listening == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		listening = config.SleepChanged.Listeners()
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("the camera was not let go")
	}
	for deadline := time.Now().Add(5 * time.Second); f.listener() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("the port is still open")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	ended := f.pageGen != page
	f.mu.Unlock()
	if !ended {
		t.Error("the camera pages' streams go on")
	}
	if f.wanted() {
		t.Error("wanted while asleep")
	}
	if !config.Get().CamStream.On {
		t.Error("the switch was changed")
	}
	if err := config.Set().Presence().Asleep(false); err != nil {
		t.Fatal(err)
	}
	if !f.wanted() {
		t.Error("not wanted after waking")
	}
}
