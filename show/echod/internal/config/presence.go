package config

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// Presence is the camera watching the room for somebody near (feature/presence): off on a new device.
// While it is on, Home Assistant has a Motion sensor, and with ScreenOff set the screen goes dark
// once nobody has been near for that many minutes, and lights again when somebody is.
type Presence struct {
	On bool `json:"on,omitempty"`

	// ScreenOff is minutes without anybody near before the screen goes dark; 0 leaves it on. A new
	// setting starts at DefaultPresenceScreenOff (see PresenceScreenOff).
	ScreenOff    int  `json:"screen_off,omitempty"`
	ScreenOffSet bool `json:"screen_off_set,omitempty"`

	// Sensitivity is 1 to 100; 0 is the default, 50.
	Sensitivity int `json:"sensitivity,omitempty"`

	// Gestures: a hand held over the camera stops a ring and is an event for Home Assistant.
	Gestures bool `json:"gestures,omitempty"`

	// Person: a model looks for a person in the camera's picture (feature/person).
	Person bool `json:"person,omitempty"`

	// Sensor is the Home Assistant entity that says whether somebody is in the room, SleepSensor the one
	// that says its people are asleep and HomeSensor the one that says whether anybody is at home
	// (feature/presence, room.go). "" is none, each on its own.
	Sensor      string `json:"sensor,omitempty"`
	SleepSensor string `json:"sleep_sensor,omitempty"`
	HomeSensor  string `json:"home_sensor,omitempty"`

	// Asleep and Away are what SleepSensor and HomeSensor said last, kept so that neither a sensor that
	// drops out nor a restart changes anything: above all, neither turns a camera on.
	Asleep bool `json:"asleep,omitempty"`
	Away   bool `json:"away,omitempty"`
}

// Sleeping is whether the Sleep sensor has the device asleep.
func (p Presence) Sleeping() bool { return p.SleepSensor != "" && p.Asleep }

// NobodyHome is whether the Home sensor says everybody is out.
func (p Presence) NobodyHome() bool { return p.HomeSensor != "" && p.Away }

// Asleep is whether the device is asleep now. The screen is out then and no camera function runs, over
// whatever the camera's switches say: it is a lock above them, and none of them is changed by it.
func Asleep() bool { return Get().Presence.Sleeping() }

// SleepChanged fires with Asleep's new value when it changes, for what has a camera open to let it go.
// Listeners must not block.
var SleepChanged hook.Hook[bool]

// PresenceSensitivity is the sensitivity in force.
func (p Presence) PresenceSensitivity() int {
	if p.Sensitivity <= 0 {
		return 50
	}
	return min(p.Sensitivity, 100)
}

// DefaultPresenceScreenOff is the screen's wait before anybody has chosen one.
const DefaultPresenceScreenOff = 5

// PresenceScreenOff is the wait in force: the one chosen, or the default.
func (p Presence) PresenceScreenOff() int {
	if !p.ScreenOffSet {
		return DefaultPresenceScreenOff
	}
	return p.ScreenOff
}

type PresenceWriter struct{ st *Store }

func (w PresenceWriter) On(v bool) error {
	return w.st.Update(func(c *Config) { c.Presence.On = v })
}

func (w PresenceWriter) Gestures(v bool) error {
	return w.st.Update(func(c *Config) { c.Presence.Gestures = v })
}

func (w PresenceWriter) Person(v bool) error {
	return w.st.Update(func(c *Config) { c.Presence.Person = v })
}

func (w PresenceWriter) Sensitivity(v int) error {
	return w.st.Update(func(c *Config) { c.Presence.Sensitivity = min(max(v, 1), 100) })
}

func (w PresenceWriter) ScreenOff(minutes int) error {
	return w.st.Update(func(c *Config) { c.Presence.ScreenOff, c.Presence.ScreenOffSet = minutes, true })
}

func (w PresenceWriter) Sensor(entity string) error {
	return w.st.Update(func(c *Config) { c.Presence.Sensor = entity })
}

// SleepSensor names the Sleep sensor; none wakes the device.
func (w PresenceWriter) SleepSensor(entity string) error {
	return w.sleeping(func(p *Presence) {
		p.SleepSensor = entity
		p.Asleep = p.Asleep && entity != ""
	})
}

// Asleep keeps what the Sleep sensor said.
func (w PresenceWriter) Asleep(v bool) error {
	return w.sleeping(func(p *Presence) { p.Asleep = v })
}

// sleeping changes what Sleeping goes by, and says so when that changed it. The change holds in memory
// even where it could not be written, so it is told either way.
func (w PresenceWriter) sleeping(change func(*Presence)) error {
	var was, is bool
	err := w.st.Update(func(c *Config) {
		was = c.Presence.Sleeping()
		change(&c.Presence)
		is = c.Presence.Sleeping()
	})
	if was != is {
		SleepChanged.Emit(is)
	}
	return err
}

// HomeSensor names the Home sensor; none has somebody at home.
func (w PresenceWriter) HomeSensor(entity string) error {
	return w.st.Update(func(c *Config) {
		c.Presence.HomeSensor = entity
		c.Presence.Away = c.Presence.Away && entity != ""
	})
}

// Away keeps what the Home sensor said.
func (w PresenceWriter) Away(v bool) error {
	return w.st.Update(func(c *Config) { c.Presence.Away = v })
}
