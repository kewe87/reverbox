//go:build !reverbox

package component

import (
	"slices"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Without a profile the entities are listed as the features made them, and everything is carried.
func TestNoProfileChangesNothing(t *testing.T) {
	ents := []esphome.Entity{
		&esphome.Switch{Base: esphome.Base{ObjectID: "snapcast"}},
		&esphome.Switch{Base: esphome.Base{ObjectID: "dlna"}},
		&esphome.Switch{Base: esphome.Base{ObjectID: "off_by_itself", DisabledByDefault: true}},
	}
	got := Profile(slices.Clone(ents), config.Defaults())
	if !slices.Equal(got, ents) {
		t.Errorf("listed %d entities, want the %d given", len(got), len(ents))
	}
	for i, want := range []bool{false, false, true} {
		if d := ents[i].(*esphome.Switch).DisabledByDefault; d != want {
			t.Errorf("%s disabled by default = %v, want %v", ents[i].Object(), d, want)
		}
	}
	for _, name := range []string{"snapcast", "cast", "tailscale", "spotify_connect"} {
		if !Shipped(name) || ProfileHides(name) {
			t.Errorf("%s is left out without a profile", name)
		}
	}
}
