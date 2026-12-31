package hastate

import (
	"context"
	"testing"

	"github.com/ygelfand/go-esphome-device/api"
)

// Current is only what arrived since Home Assistant last asked what to follow; State keeps the last value.
func TestCurrentForgetsAnEarlierConnection(t *testing.T) {
	tr := &Tracker{wanted: map[string][]Key{}, values: map[Key]string{}}
	const entity = "binary_sensor.room"
	if got := tr.Current(entity); got != "" {
		t.Fatalf("before anything: %q", got)
	}
	send := func(v string) {
		if err := tr.Handle(context.Background(), nil, &api.HomeAssistantStateResponse{EntityId: entity, State: v}); err != nil {
			t.Fatal(err)
		}
	}
	subscribe := func() {
		if err := tr.Handle(context.Background(), nil, &api.SubscribeHomeAssistantStatesRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	send("off")
	if got := tr.Current(entity); got != "off" {
		t.Fatalf("Current = %q, want off", got)
	}
	subscribe()
	if got := tr.Current(entity); got != "" {
		t.Fatalf("Current = %q after a new subscription, want nothing", got)
	}
	if got := tr.State(entity); got != "off" {
		t.Fatalf("State = %q, want the last value kept", got)
	}
	send("off") // the same as before: no change to tell, but it is current again
	if got := tr.Current(entity); got != "off" {
		t.Fatalf("Current = %q, want off", got)
	}
}
