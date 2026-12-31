package emptyroom

import (
	"log/slog"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Mute the microphone in an empty room goes a step further than overhearing: after the same wait the
// microphones are cut, so that the mute light shows the device is not listening (feature/mute's ForRoom,
// which never takes over or lifts a mute somebody chose). The ring stays dark and nothing sounds.
//
// They are cut only while everything that empties the room holds, and nothing else wants them: a turn, a
// question from Home Assistant, a call, a ringing alarm or timer, the baby monitor, the ambient noise
// sensor, the clap gesture, an add-on listening, takes or an announcement being recorded, talk back. The
// moment any of that is not so, they are given back.

// settle is how long nothing has to have wanted the microphones before they are cut again, so that the
// gap between a question and its answer's turn, or between two of anything, does not cut them.
const settle = 10 * time.Second

// newMuteEntities are the switch for the mute, and the sensor saying the mute on now is the room's.
func newMuteEntities(r *Room) (*esphome.Switch, *esphome.BinarySensor) {
	sw := &esphome.Switch{Base: esphome.Base{
		ObjectID: "mute_microphone_in_empty_room",
		DeviceID: component.DeviceMicrophone,
		Name:     "Mute the microphone in an empty room",
		Icon:     "mdi:microphone-off",
		Category: esphome.CategoryConfig,
	}}
	sw.OnCommand = r.SetMute
	by := &esphome.BinarySensor{Base: esphome.Base{
		ObjectID: "muted_by_empty_room",
		DeviceID: component.DeviceMicrophone,
		Name:     "Muted by the empty room",
		Icon:     "mdi:home-off-outline",
		Category: esphome.CategoryDiagnostic,
	}}
	return sw, by
}

// CanMute is whether the mute is offered on this device.
func (r *Room) CanMute() bool { return r.mutes() }

// SetMute is the switch, from Home Assistant or the setup page.
func (r *Room) SetMute(on bool) {
	if err := config.Set().MuteEmptyRoom(on); err != nil {
		slog.Error("saving a setting failed", "setting", r.mute.ObjectID, "err", err)
	}
	r.mute.Set(config.Get().Wake.MuteEmptyRoom)
	slog.Info("setting changed", "setting", r.mute.ObjectID, "using", on)
	r.poke()
}

// Ask is the microphones being about to be needed: they are given back before this returns.
func (r *Room) Ask() {
	r.mu.Lock()
	r.neededAt = r.now()
	r.mu.Unlock()
	r.forRoom(r.toMute)
	r.poke()
}

// toMute is whether the microphones are to be cut now. feature/mute asks it with its lock held, so
// nothing here may move or wait on the mute.
func (r *Room) toMute() bool {
	c := r.settings()
	why := r.needed()
	now := r.now()
	r.mu.Lock()
	if why != "" {
		r.neededAt = now
	}
	neededAt := r.neededAt
	r.mu.Unlock()

	since := r.look(c.Presence.Sensor)
	wait := time.Duration(c.Wake.EmptyRoomMinutes()) * time.Minute
	empty := c.Wake.MuteEmptyRoom && !since.IsZero() && now.Sub(since) >= wait

	held := ""
	if empty {
		held = why
	}
	r.mu.Lock()
	said := r.held
	r.held = held
	r.mu.Unlock()
	if held != "" && held != said {
		slog.Info("the room is empty, the microphones stay on", "for", held)
	}

	if !empty || why != "" || r.busy() {
		return false
	}
	return neededAt.IsZero() || now.Sub(neededAt) >= settle
}
