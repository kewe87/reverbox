package config

import (
	"slices"
	"time"
)

// Timers is what the device remembers of its timers: its own, and Home Assistant's. Home Assistant
// holds its timers in memory and comes back from a restart without them, so what is written here is then
// the only record that somebody is waiting for one.
type Timers struct {
	Local         []LocalTimer     `json:"local,omitempty"`
	HomeAssistant []HATimer        `json:"home_assistant,omitempty"`
	Dismissed     []DismissedTimer `json:"dismissed,omitempty"`
}

// HATimer is one timer Home Assistant holds, under its id there.
type HATimer struct {
	ID    string        `json:"id"`
	Name  string        `json:"name,omitempty"`
	Total time.Duration `json:"total"`

	// Finish is when it goes off. Zero for a paused one, where Left is what it has to run and PausedAt
	// when it was paused.
	Finish   time.Time     `json:"finish,omitempty"`
	Left     time.Duration `json:"left,omitempty"`
	PausedAt time.Time     `json:"paused_at,omitempty"`
}

// DismissedTimer is a timer of Home Assistant's stopped on the device, and until when Home Assistant's
// word of it is passed over.
type DismissedTimer struct {
	ID    string    `json:"id"`
	Until time.Time `json:"until"`
}

func (t Timers) clone() Timers {
	return Timers{Local: slices.Clone(t.Local), HomeAssistant: slices.Clone(t.HomeAssistant), Dismissed: slices.Clone(t.Dismissed)}
}

// LocalTimer is one timer set on the device, as an absolute finish time rather than a duration left.
// A duration left means nothing after the process stops; a finish time means the same thing however
// long the device was off and whatever the clock did in between.
type LocalTimer struct {
	ID    string        `json:"id"`
	Name  string        `json:"name,omitempty"`
	Total time.Duration `json:"total"`

	// Finish is when it goes off. Zero for a timer that is paused, where Left is what it has to run.
	Finish time.Time     `json:"finish,omitempty"`
	Left   time.Duration `json:"left,omitempty"`

	// HA is the id of the timer standing for this one in Home Assistant's timer list, while it has one.
	HA string `json:"ha,omitempty"`
}

type TimersWriter struct{ st *Store }

// Local replaces the remembered timers. Written when one is set, canceled or finishes, and never on
// a tick: every set marshals the whole config and fsyncs it.
func (w TimersWriter) Local(list []LocalTimer) error {
	return w.st.Update(func(c *Config) { c.Timers.Local = slices.Clone(list) })
}

// Foreign replaces the remembered timers of Home Assistant's and the ones stopped here. Written when one
// of them changes, never on a tick.
func (w TimersWriter) Foreign(list []HATimer, dismissed []DismissedTimer) error {
	return w.st.Update(func(c *Config) {
		c.Timers.HomeAssistant, c.Timers.Dismissed = slices.Clone(list), slices.Clone(dismissed)
	})
}
