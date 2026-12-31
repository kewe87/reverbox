package emptyroom

import (
	"log/slog"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/api"
	"github.com/HuskerMinion/techo5/echod/internal/feature/detect"
	"github.com/HuskerMinion/techo5/echod/internal/feature/hastate"
	"github.com/HuskerMinion/techo5/echod/internal/feature/mute"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/takes"
	"github.com/HuskerMinion/techo5/echod/internal/feature/talkback"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/buttons"
)

func init() {
	component.Register(component.Device, Get(), component.Order(84))
}

var (
	once   sync.Once
	shared *Room
)

// Get is the room, listening to what tells it that somebody is there from the moment it is built.
func Get() *Room {
	once.Do(func() { shared = build() })
	return shared
}

func build() *Room {
	r := newRoom(world{
		now:      time.Now,
		settings: config.Get,
		state:    homeState,
		busy:     func() bool { return voice.Get().Busy() || phone.Get().Busy() },
		talking:  func() bool { return phone.Get().State().Phase == phone.Talking },
		seen:     cameraSees,
		cut: func() bool {
			on, err := mute.Get().Muted()
			return err == nil && on && mute.Get().CutHere()
		},
		// The stream to Home Assistant's wake word engine stops and starts with the room.
		changed: func() { voice.Get().WakeOnHAChanged() },
		mutes:   func() bool { return mute.Get().RoomCanMute() },
		byRoom:  func() bool { return mute.Get().ByRoom() },
		forRoom: func(want func() bool) { mute.Get().ForRoom(want) },
		needed:  needed,
	})
	// Given back before whatever wants them looks: a turn from a button or Home Assistant, or its question.
	voice.MicNeeded.Listen(func(struct{}) { r.Ask() })
	// The microphones brought back by somebody, with the button or a switch, is somebody there.
	mute.Get().Unmuted.Listen(func(struct{}) { r.Used() })
	phone.Get().Changed.Listen(func(phone.State) { r.poke() })
	voice.EmptyRoomBy(r.Empty)
	detect.EmptyRoomBy(r.Empty)
	voice.Changed.Listen(r.turn)
	buttons.Get().Events.Listen(func(buttons.Event) { r.Used() })
	r.followScreen()
	mute.Get().Changed.Listen(func(bool) { r.poke() })
	// Looked at as it arrives, so an "on" that is soon over still starts the wait afresh.
	hastate.Get().Changed.Listen(func(u hastate.Update) {
		if sensor := config.Get().Presence.Sensor; u.Attribute == "" && u.Entity == sensor {
			r.look(sensor)
			r.poke()
		}
	})
	return r
}

// needed is what wants the microphones now, "" for nothing. A switch that has them listen all the time
// counts whether or not anybody is listening: the baby monitor may be opened at any moment, and is refused
// while they are muted.
func needed() string {
	c := config.Get()
	switch {
	case voice.Get().Busy(), voice.Get().Asking():
		return "a conversation"
	case phone.Get().Busy():
		return "a call"
	case ring.IsSounding(), ring.Offered():
		return "an alarm or timer"
	case talkback.Get().Busy():
		return "talking through a camera"
	case takes.Get().Holding():
		return "takes being recorded"
	case announce.Get().Recording():
		return "an announcement being recorded"
	case c.Security.Baby:
		return "the baby monitor"
	case c.Microphone.Noise:
		return "the ambient noise sensor"
	case c.Microphone.Claps:
		return "the clap gesture"
	case addonhost.Get().MicWanted():
		return "an add-on"
	}
	return ""
}

// homeState is what Home Assistant says of an entity now: nothing while it is not connected.
func homeState(entity string) string {
	if !api.Get().Connected() {
		return ""
	}
	return hastate.Get().Current(entity)
}

// newRoom is the room and its entities in a world.
func newRoom(w world) *Room {
	r := &Room{
		world: w,
		wake:  make(chan struct{}, 1),
		ignore: &esphome.Switch{Base: esphome.Base{
			ObjectID: "ignore_wake_word_in_empty_room",
			DeviceID: component.DeviceMicrophone,
			Name:     "Ignore the wake word in an empty room",
			Icon:     "mdi:home-off-outline",
			Category: esphome.CategoryConfig,
		}},
		after: &esphome.Number{
			Base: esphome.Base{
				ObjectID: "empty_room_after",
				DeviceID: component.DeviceMicrophone,
				Name:     "Empty room after",
				Icon:     "mdi:timer-outline",
				Category: esphome.CategoryConfig,
			},
			Min: config.MinEmptyRoomAfter, Max: config.MaxEmptyRoomAfter, Step: 1, Unit: "min",
			Mode: esphome.NumberBox,
		},
		listening: &esphome.BinarySensor{Base: esphome.Base{
			ObjectID: "listening_for_wake_word",
			DeviceID: component.DeviceMicrophone,
			Name:     "Listening for the wake word",
			Icon:     "mdi:ear-hearing",
			Category: esphome.CategoryDiagnostic,
		}},
	}
	r.ignore.OnCommand = r.SetIgnore
	r.after.OnCommand = func(v float32) {
		if err := config.Set().EmptyRoomAfter(int(v + 0.5)); err != nil {
			slog.Error("saving a setting failed", "setting", r.after.ObjectID, "err", err)
		}
		minutes := config.Get().Wake.EmptyRoomMinutes()
		r.after.Set(float32(minutes))
		slog.Info("setting changed", "setting", r.after.ObjectID, "using", minutes)
		r.poke()
	}
	r.sensor = newSensorEntity(r)
	r.mute, r.mutedBy = newMuteEntities(r)
	return r
}

// SetIgnore is Ignore the wake word in an empty room, from Home Assistant or the setup page.
func (r *Room) SetIgnore(on bool) {
	if err := config.Set().IgnoreEmptyRoom(on); err != nil {
		slog.Error("saving a setting failed", "setting", r.ignore.ObjectID, "err", err)
	}
	r.ignore.Set(config.Get().Wake.IgnoreEmptyRoom)
	slog.Info("setting changed", "setting", r.ignore.ObjectID, "using", on)
	r.poke()
}

func (r *Room) Name() string { return "empty room" }

// Entities are its own three, and Presence sensor on a device without a screen (sensor.go).
func (r *Room) Entities() []esphome.Entity {
	out := []esphome.Entity{r.ignore, r.after, r.listening}
	if r.sensor != nil {
		out = append(out, r.sensor)
	}
	// The mute is offered only where software can give the microphones back.
	if r.mutes() {
		out = append(out, r.mute, r.mutedBy)
	}
	return out
}

func (r *Room) Restore(c config.Config) {
	r.ignore.Set(c.Wake.IgnoreEmptyRoom)
	r.mute.Set(c.Wake.MuteEmptyRoom)
	r.after.Set(float32(c.Wake.EmptyRoomMinutes()))
	if r.sensor != nil {
		r.sensor.Set(c.Presence.Sensor)
		follow(c.Presence.Sensor)
	}
	slog.Info("restored", "what", "empty room", "on", c.Wake.IgnoreEmptyRoom, "mute", c.Wake.MuteEmptyRoom, "sensor", c.Presence.Sensor != "",
		"after_min", c.Wake.EmptyRoomMinutes())
}
