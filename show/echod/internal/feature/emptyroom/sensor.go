//go:build dot

package emptyroom

import (
	"log/slog"
	"regexp"
	"strings"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/hastate"
)

// entityMax is the longest entity ID Home Assistant has.
const entityMax = 255

var entityID = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)

// newSensorEntity is Presence sensor: the entity in Home Assistant that says whether somebody is in the
// room, as its entity ID. A device with a screen has it from feature/presence (room.go).
func newSensorEntity(r *Room) *esphome.Text {
	t := &esphome.Text{
		Base:      esphome.Base{ObjectID: "presence_sensor", Name: "Presence sensor", Icon: "mdi:account-eye", Category: esphome.CategoryConfig},
		MaxLength: entityMax,
		Mode:      esphome.TextPlain,
	}
	t.OnCommand = func(v string) {
		v = strings.ToLower(strings.TrimSpace(v))
		was := config.Get().Presence.Sensor
		if v != "" && !entityID.MatchString(v) {
			slog.Warn("presence: not an entity ID, left as it was", "setting", t.ObjectID)
			t.Set(was)
			return
		}
		if err := config.Set().Presence().Sensor(v); err != nil {
			slog.Error("saving a setting failed", "setting", t.ObjectID, "err", err)
		}
		t.Set(config.Get().Presence.Sensor)
		if v == was {
			return
		}
		slog.Info("setting changed", "setting", t.ObjectID, "set", v != "")
		follow(v)
		component.Reconnect.Emit(struct{}{}) // Home Assistant asks what to follow once a connection
		r.poke()
	}
	return t
}

// follow has Home Assistant send the sensor's state.
func follow(sensor string) { hastate.Get().Follow("empty room", hastate.Key{Entity: sensor}) }
