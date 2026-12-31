//go:build linux

package rescuewatch

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// unit is a watcher's device in a test, with a clock the test moves.
type unit struct {
	now            time.Time
	online         bool
	held           string
	unwanted       bool
	ready, enter   error
	did            []string
	duringAnnounce func()
}

func watched() (*watch, *unit) {
	d := &unit{now: time.Now()}
	w := &watch{
		now:    func() time.Time { return d.now },
		online: func(context.Context) bool { return d.online },
		held:   func() string { return d.held },
		wanted: func() bool { return !d.unwanted },
		ready:  func(context.Context) error { return d.ready },
		announce: func() {
			d.did = append(d.did, "announce")
			if d.duringAnnounce != nil {
				d.duringAnnounce()
			}
		},
		enter:  func(context.Context) error { d.did = append(d.did, "enter"); return d.enter },
		forget: func() error { d.did = append(d.did, "forget"); return nil },
	}
	return w, d
}

// pass has the watcher look as often as it does, for a while.
func pass(t *testing.T, w *watch, d *unit, long time.Duration) {
	for range int(long / every) {
		d.now = d.now.Add(every)
		w.look(t.Context())
	}
}

var gone = []string{"announce", "enter"}

// A quarter of an hour without Wi-Fi, and not before: said first, then done, once. The first look is what
// finds the network gone, so the quarter of an hour counts from there.
func TestGoesAfterAQuarterOfAnHour(t *testing.T) {
	w, d := watched()
	pass(t, w, d, after)
	if len(d.did) != 0 {
		t.Fatalf("before the time: %q", d.did)
	}
	pass(t, w, d, every)
	if !slices.Equal(d.did, gone) {
		t.Fatalf("at the time: %q", d.did)
	}
	// Should it still be here, not again for as long.
	pass(t, w, d, after-every)
	if len(d.did) != 2 {
		t.Errorf("tried again too soon: %q", d.did)
	}
	pass(t, w, d, every)
	if len(d.did) != 4 {
		t.Errorf("not tried again: %q", d.did)
	}
}

// A network in between starts the time over.
func TestANetworkStartsItOver(t *testing.T) {
	w, d := watched()
	pass(t, w, d, after-every)
	d.online = true
	pass(t, w, d, every)
	d.online = false
	pass(t, w, d, after)
	if len(d.did) != 0 {
		t.Errorf("went all the same: %q", d.did)
	}
}

// Music, somebody setting up the Wi-Fi, an update or anything else a restart would cut off holds it off, and
// the quarter of an hour starts over once that has ended.
func TestHeldOff(t *testing.T) {
	for _, why := range []string{"media", "setup", "update", "timer", "ring", "alarm"} {
		t.Run(why, func(t *testing.T) {
			w, d := watched()
			d.held = why
			pass(t, w, d, 2*time.Hour)
			if len(d.did) != 0 {
				t.Fatalf("went during it: %q", d.did)
			}
			d.held = ""
			pass(t, w, d, after-every)
			if len(d.did) != 0 {
				t.Fatalf("went soon after it ended: %q", d.did)
			}
			pass(t, w, d, every)
			if !slices.Equal(d.did, gone) {
				t.Errorf("after it: %q", d.did)
			}
		})
	}
}

// Switched off, it goes nowhere, network or not; switched on again, the quarter of an hour starts then.
func TestSwitchedOff(t *testing.T) {
	w, d := watched()
	d.unwanted = true
	pass(t, w, d, 24*time.Hour)
	if len(d.did) != 0 {
		t.Fatalf("went although switched off: %q", d.did)
	}
	d.unwanted = false
	pass(t, w, d, after-every)
	if len(d.did) != 0 {
		t.Fatalf("went soon after it was switched on: %q", d.did)
	}
	pass(t, w, d, every)
	if !slices.Equal(d.did, gone) {
		t.Errorf("after it: %q", d.did)
	}
}

// Something that begins while the announcement is heard holds it off like anything before it.
func TestHeldWhileItSaysSo(t *testing.T) {
	for name, begin := range map[string]func(*unit){
		"something begins":   func(d *unit) { d.held = "timer" },
		"it is switched off": func(d *unit) { d.unwanted = true },
	} {
		t.Run(name, func(t *testing.T) {
			w, d := watched()
			d.duringAnnounce = func() { begin(d) }
			pass(t, w, d, after+every)
			if !slices.Equal(d.did, []string{"announce"}) {
				t.Errorf("%q", d.did)
			}
		})
	}
}

// An alarm keeps the device where it is for half a day before it rings.
func TestAlarmSoon(t *testing.T) {
	now := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC)
	for want, next := range map[bool][]time.Time{
		true:  {now.Add(time.Minute), now.Add(11 * time.Hour), now.Add(alarmAhead)},
		false: {{}, now.Add(alarmAhead + time.Minute), now.Add(48 * time.Hour)},
	} {
		for _, at := range next {
			if got := alarmSoon(at, now); got != want {
				t.Errorf("%v before it: %v", at.Sub(now), got)
			}
		}
	}
	if alarmSoon(now.Add(time.Hour), time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("a clock that was never set says an alarm is near")
	}
}

// Without a rescue system that is ready nothing is said and nothing done.
func TestNothingWithoutARescueSystem(t *testing.T) {
	w, d := watched()
	d.ready = errors.New("no rescue system")
	pass(t, w, d, 24*time.Hour)
	if len(d.did) != 0 {
		t.Errorf("%q", d.did)
	}
}

// A network that comes back while it is being said keeps the device where it is.
func TestBackWhileItSaysSo(t *testing.T) {
	w, d := watched()
	d.duringAnnounce = func() { d.online = true }
	pass(t, w, d, after+every)
	if !slices.Equal(d.did, []string{"announce"}) {
		t.Errorf("%q", d.did)
	}
}

// Once it has been on a network for a while, the count of returns is forgotten, once.
func TestForgetsTheReturnsOnceSteady(t *testing.T) {
	w, d := watched()
	d.online = true
	pass(t, w, d, steady)
	if len(d.did) != 0 {
		t.Fatalf("forgot at once: %q", d.did)
	}
	pass(t, w, d, time.Hour)
	if !slices.Equal(d.did, []string{"forget"}) {
		t.Errorf("%q", d.did)
	}
}
