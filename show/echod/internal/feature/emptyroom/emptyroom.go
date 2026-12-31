// Package emptyroom has the device overhear its wake word while the room is empty. A device in a room
// nobody is in still hears the next one through the door and answers it; told by a presence sensor in
// Home Assistant that nobody is there, it lets what it hears go (feature/detect, feature/voice).
//
// The engines go on running, so it listens again the moment the sensor says somebody is there: only what
// they hear is dropped. No light, ring or sound goes with it, and the microphone mute is left alone. Mute
// the microphone in an empty room (mute.go) cuts them besides.
//
// The room is empty only while all of this holds, and anything unsure counts as somebody there:
//
//   - Ignore the wake word in an empty room, or Mute the microphone in one, is on and a Presence sensor is
//     named;
//   - the sensor has said off without a break for Empty room after. Anything else it says, nothing said
//     yet, and no connection to Home Assistant are all somebody there;
//   - nobody has used the device in that time: a button, the screen, something said to it or a call;
//   - the device's own camera, where it is watching, has seen nobody near in that time;
//   - no turn is running and no call is up.
package emptyroom

import (
	"context"
	"log/slog"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

// world is what the room is judged by, which a test stands in for.
type world struct {
	now      func() time.Time
	settings func() config.Config
	// state is what Home Assistant says of an entity now, "" when it says nothing.
	state func(entity string) string
	// busy is a turn or a call running, talking a call that is up, and cut the microphones cut.
	busy, talking, cut func() bool
	// seen is the device's own camera seeing somebody near.
	seen func() bool
	// changed is told when the room becomes empty or stops being it.
	changed func()

	// mutes is whether software can cut the microphones here and give them back, and byRoom whether the
	// mute on now is the room's. forRoom cuts them while want says so and gives them back once it does not
	// (feature/mute), and needed is what else wants them now, "" for nothing.
	mutes, byRoom func() bool
	forRoom       func(want func() bool)
	needed        func() string
}

// Room is whether anybody is there to say the wake word.
type Room struct {
	world

	ignore    *esphome.Switch
	after     *esphome.Number
	listening *esphome.BinarySensor
	// sensor is Presence sensor (sensor.go).
	sensor *esphome.Text
	// mute is Mute the microphone in an empty room, and mutedBy whether it is the room that muted (mute.go).
	mute    *esphome.Switch
	mutedBy *esphome.BinarySensor

	wake chan struct{}

	mu sync.Mutex
	// entity is the sensor offSince is of, and offSince since when it has said nobody without a break.
	entity   string
	offSince time.Time
	// used is when somebody last used the device, and spoke that something was said in the turn running.
	used  time.Time
	spoke bool
	// empty is what the log last said.
	empty bool
	// neededAt is when something else last wanted the microphones, and held what has them kept on in an
	// empty room, as the log last said.
	neededAt time.Time
	held     string
}

// look reads the sensor, and reports since when nobody has been there: zero while somebody may be.
func (r *Room) look(entity string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entity != r.entity {
		r.entity, r.offSince = entity, time.Time{}
	}
	// Only "off" is nobody. On, unavailable, unknown, nothing said yet and no Home Assistant are all
	// somebody there: the device listens unless it is told the room is empty.
	if entity == "" || r.state(entity) != "off" {
		r.offSince = time.Time{}
		return time.Time{}
	}
	if r.offSince.IsZero() {
		r.offSince = r.now()
	}
	if r.used.After(r.offSince) {
		return r.used
	}
	return r.offSince
}

// Empty is whether the room is empty now, so that what is heard is to be let go.
func (r *Room) Empty() bool {
	c := r.settings()
	since := r.look(c.Presence.Sensor)
	if !c.Wake.IgnoreEmptyRoom || since.IsZero() {
		return false
	}
	if r.now().Sub(since) < time.Duration(c.Wake.EmptyRoomMinutes())*time.Minute {
		return false
	}
	return !r.busy()
}

// Used notes somebody at the device, who counts as there for Empty room after from now.
func (r *Room) Used() {
	r.mu.Lock()
	r.used = r.now()
	r.mu.Unlock()
	r.poke()
}

// turn is the conversation moving on. A turn in which something was said keeps the room occupied from its
// end; one nobody answered, as a question asked by Home Assistant to an empty room, does not.
func (r *Room) turn(s voice.State) {
	r.mu.Lock()
	r.spoke = r.spoke || s.Heard != ""
	spoke := r.spoke
	if spoke {
		r.used = r.now()
		r.spoke = s.Phase != "idle"
	}
	r.mu.Unlock()
	if spoke {
		r.poke()
	}
}

// evaluate takes what holds now to the log, Listening for the wake word, and whatever else goes by it.
func (r *Room) evaluate() {
	if r.talking() || r.seen() {
		r.mu.Lock()
		r.used = r.now()
		r.mu.Unlock()
	}
	r.forRoom(r.toMute) // first, so that what follows reads what holds after it
	empty := r.Empty()
	r.listening.Set(!empty && !r.cut())
	r.mutedBy.Set(r.byRoom())

	r.mu.Lock()
	was := r.empty
	r.empty = empty
	r.mu.Unlock()
	if was == empty {
		return
	}
	if empty {
		slog.Info("wake words ignored: the room is empty", "after_min", r.settings().Wake.EmptyRoomMinutes())
	} else {
		slog.Info("wake words listening again: somebody may be in the room")
	}
	r.changed()
}

func (r *Room) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Run looks as things change, and once a second for the wait and for Home Assistant going away.
func (r *Room) Run(ctx context.Context) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		r.evaluate()
		select {
		case <-ctx.Done():
			r.forRoom(func() bool { return false }) // nobody is left to give them back
			return nil
		case <-r.wake:
		case <-tick.C:
		}
	}
}
