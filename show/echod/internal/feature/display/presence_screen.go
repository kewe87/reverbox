//go:build !dot

package display

import (
	"log/slog"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
)

// The screen and the room (feature/presence): with presence detection on and a wait set, the screen
// goes dark once nobody has been near for that long, and lights again when somebody comes near. Never
// at night (the night has its own rules), never while something is going on (a turn, a call, a ring,
// the settings open), and never while the camera cannot see, since then an empty room is not known.
// Being spoken to lights it too: whoever said the wake word may be out of the camera's sight, across
// the room or off to one side, and wants to see the answer (techo5-spot#12). Once the turn is over it
// gets its full wait again before the empty room puts it out.
//
// The room is the camera, a Presence sensor in Home Assistant, or both (presence.Room). Over the room
// stand the Sleep sensor and the Home sensor (presence.Override): the screen goes out at once, at night
// too, and whatever lights it meanwhile keeps it only while it is used (overTick).

var awayDark struct {
	mu    sync.Mutex
	dark  bool         // the screen is out for what this file goes by, and nobody else has lit it since
	wasOn bool         // the screen was lit at the last tick
	litAt time.Time    // when it was last lit, by anything: it stays lit at least the wait from then
	why   presence.Why // what stood over the room at the last tick
	since time.Time    // since when something has
}

// restoreScreen is the screen after a start: as it was last, and out where the room or a sensor had it
// out, which then still has it and lights it once that is over.
func (d *Display) restoreScreen(s config.Screen) {
	why := presence.Override()
	if !s.On || why == presence.Nothing && !s.RoomDark {
		d.apply(s.On, s.Brightness, false)
		return
	}
	awayDark.mu.Lock()
	awayDark.dark, awayDark.why, awayDark.since = true, why, time.Now()
	awayDark.mu.Unlock()
	d.apply(false, s.Brightness, false)
}

// heldByRoom is a screen that is dark for the room or a sensor.
func (d *Display) heldByRoom() bool {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	awayDark.mu.Lock()
	defer awayDark.mu.Unlock()
	return !on && awayDark.dark
}

// saveRoomDark keeps config.Screen.RoomDark, writing only on a change.
func saveRoomDark(v bool) {
	if config.Get().Screen.RoomDark == v {
		return
	}
	if err := config.Set().Screen().RoomDark(v); err != nil {
		slog.Error("saving the screen state failed", "err", err)
	}
}

// roomSees is presence.Room; a variable for the tests.
var roomSees = presence.Room

// awayTick puts the screen out or lights it for the room, and reports whether it changed it. spoken
// is a turn going on (the wake word heard, an answer being given).
func (d *Display) awayTick(now time.Time, on, busy, spoken, night bool) bool {
	// A home view's page may keep it lit (addon_panelawake.go): only the empty room below listens to it,
	// not the Sleep and Home sensors.
	awake := d.viewAwake(now)
	if why := presence.Override(); why != presence.Nothing {
		return d.overTick(now, why, on, busy, spoken, night)
	}
	awayDark.mu.Lock()
	over := awayDark.why != presence.Nothing
	awayDark.mu.Unlock()
	if over && d.overEnd(now, on, night) {
		return true
	}
	after, present, empty, blind := roomSees(now)
	awayDark.mu.Lock()
	dark := awayDark.dark
	if on && (!awayDark.wasOn || spoken || awake) {
		awayDark.litAt = now // a turn or an awake page keeps it lit: the wait starts again when it is over
	}
	awayDark.wasOn = on
	litFor := now.Sub(awayDark.litAt)
	awayDark.mu.Unlock()
	set := func(v bool) {
		awayDark.mu.Lock()
		awayDark.dark = v
		awayDark.mu.Unlock()
	}
	switch {
	case dark && on:
		// Lit by something else since: a touch, a ring, Home Assistant. The room no longer owns it.
		set(false)
	case dark && !on && !night && spoken:
		// Ahead of a blind camera too: the shutter closed leaves the microphones listening.
		slog.Info("screen: spoken to, on again")
		set(false)
		d.apply(true, d.ceilingOrDefault(), false)
		return true
	case dark && !on && blind:
		// The camera stopped (the mute button, the shutter) or the Presence sensor stopped saying with
		// the screen out for an empty room: it is left as it is, for a touch or their return to light.
	case dark && !on && !night && (after == 0 || present):
		slog.Info("screen: somebody near, on again")
		set(false)
		d.apply(true, d.ceilingOrDefault(), false)
		return true
	case !dark && on && !night && !busy && after > 0 && empty >= after:
		if litFor < after {
			// Lit a moment ago (a touch, a ring) with nobody seen since: it gets its full wait.
			return false
		}
		slog.Info("screen: nobody near, off", "after", after)
		set(true)
		d.goDark()
		saveRoomDark(true)
		return true
	}
	return false
}

// overTick is awayTick while the Sleep sensor or the Home sensor has the screen out. It goes out at
// once, unless something is going on; a touch, a ring or being spoken to has it as ever, and it goes out
// again once it has been left alone as long as the night waits (nightIdle).
func (d *Display) overTick(now time.Time, why presence.Why, on, busy, spoken, night bool) bool {
	if _, up := panelCameraView(); up {
		busy = true
	}
	if _, up := panelAnnouncement(); up {
		busy = true
	}
	awayDark.mu.Lock()
	if awayDark.why == presence.Nothing {
		awayDark.since = now
	}
	awayDark.why = why
	if on && (!awayDark.wasOn || spoken || busy) {
		awayDark.litAt = now
	}
	awayDark.wasOn = on
	if on {
		awayDark.dark = false // lit by something else: it is no longer out for this
	}
	dark, since, litAt := awayDark.dark, awayDark.since, awayDark.litAt
	awayDark.mu.Unlock()
	set := func(v bool) {
		awayDark.mu.Lock()
		awayDark.dark = v
		awayDark.mu.Unlock()
	}
	d.mu.Lock()
	touched, viewAt, nightDark := d.touchedAt, d.viewAt, d.nightDark
	d.mu.Unlock()
	if !on {
		switch {
		case nightDark:
			// The night had put it out. It is this one's too now: whichever ends last lights it.
			set(true)
		case !dark:
			return false // somebody turned it off: it stays theirs
		}
		if spoken && !(night && nightStaysDark()) {
			slog.Info("screen: spoken to, on again")
			set(false)
			d.lightFromRoom(night)
			return true
		}
		return false
	}
	if busy {
		return false
	}
	used := litAt
	if touched.After(used) {
		used = touched
	}
	if viewAt.After(used) {
		used = viewAt
	}
	if used.After(since) && now.Sub(used) < nightIdle {
		return false
	}
	slog.Info("screen: off", "why", why)
	set(true)
	d.mu.Lock()
	// As the night leaves a screen it put out: a page Home Assistant asks for lights it at night.
	d.nightGlow, d.nightDark = false, night && nightTakesScreen()
	d.mu.Unlock()
	d.goDark()
	return true
}

// goDark puts a lit screen out for a while: the room is empty, it is night, a cover closed over it, or a
// sensor stands over the room. Nobody turned it off, so it is not saved as off. Nor does an earlier off
// stay saved: one turned off in Home Assistant and then lit by a ring or a pop-up, which is not saved,
// would come up off after a restart, when nothing is left to say that somebody coming near lights it
// (#1464).
func (d *Display) goDark() {
	d.apply(false, d.ceilingOrDefault(), false)
	if config.Get().Screen.On {
		return
	}
	if err := config.Set().Screen().On(true); err != nil {
		slog.Error("saving the screen state failed", "err", err)
	}
}

// overEnd is nothing standing over the room any more. A screen out for that comes back as the rest has
// it: left out for a room that is still empty, or for a night that keeps it dark.
func (d *Display) overEnd(now time.Time, on, night bool) bool {
	awayDark.mu.Lock()
	awayDark.why = presence.Nothing
	out := awayDark.dark && !on
	awayDark.dark = out
	awayDark.mu.Unlock()
	if !out {
		return false
	}
	if after, present, empty, _ := roomSees(now); !night && after > 0 && !present && empty >= after {
		saveRoomDark(true)
		return false // the room's now
	}
	awayDark.mu.Lock()
	awayDark.dark = false
	awayDark.mu.Unlock()
	if night && nightStaysDark() {
		d.mu.Lock()
		d.nightDark = true // the night's to end
		d.mu.Unlock()
		return false
	}
	slog.Info("screen: on again")
	d.lightFromRoom(night)
	return true
}

// lightFromRoom lights a screen this file had out, as the hour has it.
func (d *Display) lightFromRoom(night bool) {
	d.mu.Lock()
	d.nightDark = false
	if night {
		d.nightGlow = nightGlows()
	}
	d.mu.Unlock()
	d.apply(true, d.ceilingOrDefault(), false)
}

// watchRoom wakes the frame loop when somebody comes or goes, so a dark screen lights at once.
func (d *Display) watchRoom() {
	presence.Get().Changed.Listen(func(struct{}) { d.wake() })
	// A hand held over the camera stops whatever is ringing, as the stop word or a tap would.
	presence.Get().Gesture.Listen(func(name string) {
		if name == "cover" && ring.End() {
			d.wake()
		}
	})
}
