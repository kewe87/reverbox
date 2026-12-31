//go:build !dot

package presence

// The room as Home Assistant knows it, beside what the camera sees: three entities the owner names, each
// on its own and none needing a camera or an automation.
//
//   - Presence sensor: off for as long as Screen off when nobody is near says puts the screen out, on
//     lights it again. With the camera watching too, somebody is there as soon as either says so.
//   - Sleep sensor: on puts the screen out at once and locks every camera function (config.Asleep).
//   - Home sensor: nobody at home for awayWait puts the screen out, at night too; the camera is left as
//     it is.
//
// Nothing is ever concluded from an entity that does not say: unavailable, unknown, empty, or no
// Home Assistant. The screen goes by the last thing that was said, and sleep and away are kept on the
// device, so that neither a sensor dropping out nor a restart turns a camera on.

import (
	"context"
	"log/slog"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/api"
	"github.com/HuskerMinion/techo5/echod/internal/feature/hastate"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/camera"
)

func init() { component.Register(component.Device, rooms(), component.Order(84)) }

// awayWait is how long the Home sensor has to say nobody is at home before the screen goes by it: a
// phone that loses the network for a moment is not somebody leaving.
const awayWait = 2 * time.Minute

// Why is what has the screen out whatever the room says.
type Why string

const (
	Nothing    Why = ""
	Sleeping   Why = "asleep"
	NobodyHome Why = "nobody at home"
)

// Override is what has the screen out now: sleep before nobody at home.
func Override() Why {
	p := config.Get().Presence
	switch {
	case p.Sleeping():
		return Sleeping
	case p.NobodyHome():
		return NobodyHome
	}
	return Nothing
}

// reading is what an entity says to a yes or no question; unknown is that it does not say.
type reading int

const (
	unknown reading = iota
	no
	yes
)

// onOff reads an entity that is on or off.
func onOff(state string) reading {
	switch state {
	case "on":
		return yes
	case "off":
		return no
	}
	return unknown
}

// atHome reads whether entity says somebody is at home: a person, a tracker or a group of them (home,
// or away in not_home or a zone's name), a zone (how many are in it) or anything on or off.
func atHome(entity, state string) reading {
	switch state {
	case "home", "on":
		return yes
	case "not_home", "off":
		return no
	case "", "unavailable", "unknown":
		return unknown
	}
	if n, err := strconv.ParseFloat(state, 64); err == nil && !math.IsNaN(n) {
		if n > 0 {
			return yes
		}
		return no
	}
	switch domain, _, _ := strings.Cut(entity, "."); domain {
	case "person", "device_tracker", "group":
		return no // the name of another zone
	}
	return unknown
}

// haConnected is whether Home Assistant is there to say anything; a variable for the tests.
var haConnected = func() bool { return api.Get().Connected() }

type entities struct {
	sensorTxt, sleepTxt, homeTxt *esphome.Text

	wake chan struct{}

	mu         sync.Mutex
	said       reading   // the Presence sensor's last word
	emptySince time.Time // since when it has said nobody, without a break; zero otherwise
	awaySince  time.Time // since when the Home sensor has said nobody, not yet believed; zero otherwise
}

var rooms = sync.OnceValue(func() *entities {
	r := &entities{wake: make(chan struct{}, 1)}
	text := func(id, name, icon string, save func(string) error, now func(config.Presence) string) *esphome.Text {
		t := &esphome.Text{
			Base:      esphome.Base{ObjectID: id, Name: name, Icon: icon, Category: esphome.CategoryConfig},
			MaxLength: entityMax,
			Mode:      esphome.TextPlain,
		}
		t.OnCommand = func(v string) { r.name(t, v, save, now) }
		return t
	}
	r.sensorTxt = text("presence_sensor", "Presence sensor", "mdi:account-eye",
		func(v string) error { return config.Set().Presence().Sensor(v) },
		func(p config.Presence) string { return p.Sensor })
	r.sleepTxt = text("sleep_sensor", "Sleep sensor", "mdi:sleep",
		func(v string) error { return config.Set().Presence().SleepSensor(v) },
		func(p config.Presence) string { return p.SleepSensor })
	r.homeTxt = text("home_sensor", "Home sensor", "mdi:home-account",
		func(v string) error { return config.Set().Presence().HomeSensor(v) },
		func(p config.Presence) string { return p.HomeSensor })
	hastate.Get().Changed.Listen(func(u hastate.Update) {
		p := config.Get().Presence
		if u.Attribute == "" && (u.Entity == p.Sensor || u.Entity == p.SleepSensor || u.Entity == p.HomeSensor) {
			r.poke()
		}
	})
	return r
})

// entityMax is the longest entity ID Home Assistant has.
const entityMax = 255

var entityID = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)

// name is one of the three being set from Home Assistant: an entity ID, or nothing for none.
func (r *entities) name(t *esphome.Text, v string, save func(string) error, now func(config.Presence) string) {
	v = strings.ToLower(strings.TrimSpace(v))
	was := now(config.Get().Presence)
	if v != "" && !entityID.MatchString(v) {
		slog.Warn("presence: not an entity ID, left as it was", "setting", t.ObjectID)
		t.Set(was)
		return
	}
	if err := save(v); err != nil {
		slog.Error("saving a setting failed", "setting", t.ObjectID, "err", err)
	}
	t.Set(now(config.Get().Presence))
	if v == was {
		return
	}
	slog.Info("setting changed", "setting", t.ObjectID, "set", v != "")
	r.mu.Lock()
	r.said, r.emptySince, r.awaySince = unknown, time.Time{}, time.Time{}
	r.mu.Unlock()
	r.follow()
	component.Reconnect.Emit(struct{}{}) // Home Assistant asks what to follow once a connection
	r.changed()
	r.poke()
}

// follow has Home Assistant send the three entities' states.
func (r *entities) follow() {
	p := config.Get().Presence
	var keys []hastate.Key
	for _, e := range []string{p.Sensor, p.SleepSensor, p.HomeSensor} {
		keys = append(keys, hastate.Key{Entity: e})
	}
	hastate.Get().Follow("room", keys...)
}

func (r *entities) Name() string { return "room sensors" }

// Entities are the three, and on a device without a camera the wait the Presence sensor goes by, which
// the camera's presence detection has otherwise.
func (r *entities) Entities() []esphome.Entity {
	out := []esphome.Entity{r.sensorTxt, r.sleepTxt, r.homeTxt}
	if !camera.Available() {
		out = append(out, Get().offNum)
	}
	return out
}

func (r *entities) Restore(c config.Config) {
	r.sensorTxt.Set(c.Presence.Sensor)
	r.sleepTxt.Set(c.Presence.SleepSensor)
	r.homeTxt.Set(c.Presence.HomeSensor)
	if !camera.Available() {
		Get().offNum.Set(float32(c.Presence.PresenceScreenOff()))
	}
	r.follow()
}

func (r *entities) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// changed has the screen and the camera's watching look again.
func (r *entities) changed() {
	f := Get()
	f.poke()
	f.Changed.Emit(struct{}{})
}

// Run reads the three as they change, and once a second for the waits and for Home Assistant going away.
func (r *entities) Run(ctx context.Context) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		r.evaluate(time.Now())
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
		case <-tick.C:
		}
	}
}

// evaluate takes what the three entities say now.
func (r *entities) evaluate(now time.Time) {
	p := config.Get().Presence
	t := hastate.Get()
	changed := false
	save := func(what string, err error) {
		changed = true
		if err != nil {
			slog.Error("saving what a sensor said failed", "sensor", what, "err", err)
		}
	}

	if p.SleepSensor != "" {
		if said := onOff(t.State(p.SleepSensor)); said != unknown && (said == yes) != p.Asleep {
			slog.Info("presence: sleep sensor", "asleep", said == yes)
			save("sleep", config.Set().Presence().Asleep(said == yes))
		}
	}

	if p.HomeSensor != "" {
		said := atHome(p.HomeSensor, t.State(p.HomeSensor))
		r.mu.Lock()
		switch {
		case said == yes:
			r.awaySince = time.Time{}
		case said == no && r.awaySince.IsZero():
			r.awaySince = now
		}
		gone := said == no && now.Sub(r.awaySince) >= awayWait
		r.mu.Unlock()
		if said == yes && p.Away || gone && !p.Away {
			slog.Info("presence: home sensor", "away", gone)
			save("home", config.Set().Presence().Away(gone))
		}
	}

	said := unknown
	if p.Sensor != "" && haConnected() {
		said = onOff(t.State(p.Sensor))
	}
	r.mu.Lock()
	if said != r.said {
		r.said, r.emptySince = said, time.Time{}
		if said == no {
			r.emptySince = now
		}
		changed = true
	}
	r.mu.Unlock()

	if changed {
		r.changed()
	}
}

// Room is how the screen is to see the room, from the Presence sensor and the camera: how long it must
// be empty before the screen goes out (0 never), whether somebody is there, how long nobody has been,
// and whether that is not known now (blind), which leaves the screen as it is.
//
// Without a Presence sensor it is the camera alone. With one, somebody is there as soon as either says
// so, and the room is empty only for as long as both have said so; a camera that is not watching has no
// say, and a sensor that does not say keeps the room from being found empty.
func Room(now time.Time) (after time.Duration, present bool, empty time.Duration, blind bool) {
	after, present, empty, blind = ScreenOffAfter(), Present(), EmptyFor(now), Blind()
	p := config.Get().Presence
	if p.Sensor == "" {
		return
	}
	watched := after > 0
	present = watched && present
	cameraEmpty := empty
	after, empty, blind = time.Duration(p.PresenceScreenOff())*time.Minute, 0, false
	r := rooms()
	r.mu.Lock()
	said, since := r.said, r.emptySince
	r.mu.Unlock()
	switch {
	case present || said == yes:
		present = true
	case said == no:
		empty = max(now.Sub(since), 0)
		if watched {
			empty = min(empty, cameraEmpty)
		}
	default:
		blind = true
	}
	return
}
