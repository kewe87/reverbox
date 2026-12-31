//go:build !dot && !spot

package display

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

// The screen under the Sleep sensor and the Home sensor (presence_screen.go, overTick).

// roomDisplay is a lit screen by day, untouched for an hour, with nothing set.
func roomDisplay(t *testing.T) *Display {
	t.Helper()
	restore := config.UseWithRestore(filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(restore)
	clear := func() {
		awayDark.mu.Lock()
		awayDark.dark, awayDark.wasOn, awayDark.litAt, awayDark.why, awayDark.since = false, false, time.Time{}, presence.Nothing, time.Time{}
		awayDark.mu.Unlock()
	}
	clear()
	t.Cleanup(clear)
	oldAnnounce, oldView := panelAnnouncement, panelCameraView
	t.Cleanup(func() { panelAnnouncement, panelCameraView = oldAnnounce, oldView })
	panelAnnouncement = func() (announce.Message, bool) { return announce.Message{}, false }
	panelCameraView = func() (home.CameraView, bool) { return home.CameraView{}, false }
	d := &Display{on: true, poke: make(chan struct{}, 1), light: &esphome.Light{}, ceiling: 60}
	d.touchedAt = time.Now().Add(-time.Hour)
	d.viewAt = d.touchedAt
	return d
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func asleep(t *testing.T, v bool) {
	t.Helper()
	must(t, config.Set().Presence().SleepSensor("binary_sensor.sleep"))
	must(t, config.Set().Presence().Asleep(v))
}

func gone(t *testing.T, v bool) {
	t.Helper()
	must(t, config.Set().Presence().HomeSensor("zone.home"))
	must(t, config.Set().Presence().Away(v))
}

// frameAt is one frame's look at the room, with the screen as it is.
func (d *Display) frameAt(now time.Time, busy, spoken, night bool) {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	d.awayTick(now, on, busy, spoken, night)
}

func (d *Display) lit() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.on
}

func TestSleepAndAwayPutTheScreenOutAtOnce(t *testing.T) {
	for name, over := range map[string]func(*testing.T, bool){"sleep": asleep, "away": gone} {
		for _, night := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " by day", true: " at night"}[night], func(t *testing.T) {
				d := roomDisplay(t)
				if night {
					must(t, config.Set().Screen().AtNightDark(false, false, false)) // night light off
				}
				now := time.Now()
				d.frameAt(now, false, false, night)
				if !d.lit() {
					t.Fatal("out with nothing set")
				}
				over(t, true)
				d.frameAt(now.Add(time.Second), false, false, night)
				if d.lit() {
					t.Fatal("still lit")
				}
				over(t, false)
				d.frameAt(now.Add(time.Minute), false, false, night)
				if d.lit() == night {
					t.Fatalf("after it: lit %v at night %v", d.lit(), night)
				}
				if night && !d.nightDark {
					t.Error("not left for the night's end to light")
				}
			})
		}
	}
}

func TestANightLightComesBackAfterSleep(t *testing.T) {
	d := roomDisplay(t)
	must(t, config.Set().Screen().AtNightDark(true, false, false))
	now := time.Now()
	d.nightGlow = true
	asleep(t, true)
	d.frameAt(now, false, false, true)
	if d.lit() || d.nightGlow {
		t.Fatal("the night light stayed on over sleep")
	}
	asleep(t, false)
	d.frameAt(now.Add(time.Hour), false, false, true)
	if !d.lit() || !d.nightGlow {
		t.Fatalf("lit %v, glow %v", d.lit(), d.nightGlow)
	}
}

// Sleep beginning during a ring leaves the screen lit until the ring is over.
func TestSleepBeginningDuringARing(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	d.frameAt(now, false, false, false)
	asleep(t, true)
	d.frameAt(now.Add(time.Second), true, false, false)
	if !d.lit() {
		t.Fatal("put out under a ring")
	}
	d.frameAt(now.Add(nightIdle+2*time.Second), false, false, false)
	if d.lit() {
		t.Fatal("not out after the ring")
	}
}

// What lights the screen while asleep or away keeps it only while used: then it goes out again.
func TestAUsedScreenGoesOutAgain(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	asleep(t, true)
	d.frameAt(now, false, false, false)
	// A touch: the device lights the screen (gesture).
	d.apply(true, 60, true)
	d.touchedAt = now.Add(time.Second)
	d.frameAt(now.Add(2*time.Second), false, false, false)
	d.frameAt(now.Add(nightIdle), false, false, false)
	if !d.lit() {
		t.Fatal("out while somebody uses it")
	}
	d.frameAt(now.Add(nightIdle+2*time.Second), false, false, false)
	if d.lit() {
		t.Fatal("not out again")
	}
	// A ring: lit, kept while it rings, then out again.
	d.apply(true, 60, false)
	d.frameAt(now.Add(time.Hour), true, false, false)
	d.frameAt(now.Add(2*time.Hour), true, false, false)
	if !d.lit() {
		t.Fatal("put out under a ring")
	}
	d.frameAt(now.Add(2*time.Hour+nightIdle), false, false, false)
	if d.lit() {
		t.Fatal("not out after the ring")
	}
}

func TestSpokenToLightsASleepingScreen(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	asleep(t, true)
	d.frameAt(now, false, false, false)
	d.frameAt(now.Add(time.Minute), true, true, false)
	if !d.lit() {
		t.Fatal("the answer is not to be seen")
	}
	d.viewAt = now.Add(time.Minute)
	d.frameAt(now.Add(time.Minute), false, false, false) // the frame the lighting itself brings
	d.frameAt(now.Add(time.Minute+nightIdle+time.Second), false, false, false)
	if d.lit() {
		t.Fatal("not out again after the turn")
	}
}

func TestAScreenSomebodyTurnedOffStaysOff(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	d.apply(false, 60, true)
	asleep(t, true)
	d.frameAt(now, false, false, false)
	d.frameAt(now.Add(time.Minute), true, true, false)
	asleep(t, false)
	d.frameAt(now.Add(time.Hour), false, false, false)
	if d.lit() {
		t.Fatal("lit although somebody turned it off")
	}
}

// Sleep before nobody home: waking with everybody out leaves the screen out, coming home lights it.
func TestSleepThenNobodyHome(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	asleep(t, true)
	gone(t, true)
	d.frameAt(now, false, false, false)
	asleep(t, false)
	d.frameAt(now.Add(time.Minute), false, false, false)
	if d.lit() {
		t.Fatal("lit with nobody at home")
	}
	gone(t, false)
	d.frameAt(now.Add(2*time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("not lit on coming home")
	}
}

// The room's verdict with a Presence sensor (presence.Room): out after its minutes and not before, never
// while it is not known, on again for somebody.
func TestThePresenceSensorAndTheScreen(t *testing.T) {
	d := roomDisplay(t)
	was := roomSees
	t.Cleanup(func() { roomSees = was })
	now := time.Now()
	var since time.Time // the sensor has said nobody since; zero for somebody
	blind := false
	roomSees = func(at time.Time) (time.Duration, bool, time.Duration, bool) {
		switch {
		case blind:
			return 5 * time.Minute, false, 0, true
		case since.IsZero():
			return 5 * time.Minute, true, 0, false
		}
		return 5 * time.Minute, false, at.Sub(since), false
	}
	d.frameAt(now.Add(-time.Hour), false, false, false) // lit long before the room emptied
	since = now
	d.frameAt(now.Add(4*time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("out before the minutes were over")
	}
	d.frameAt(now.Add(5*time.Minute+10*time.Second), false, false, false)
	if d.lit() {
		t.Fatal("still lit with the room empty")
	}
	blind = true
	d.frameAt(now.Add(6*time.Minute), false, false, false)
	if d.lit() {
		t.Fatal("a dropout lit the empty room")
	}
	blind, since = false, time.Time{}
	d.frameAt(now.Add(7*time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("not lit for somebody")
	}
	blind = true
	d.frameAt(now.Add(time.Hour), false, false, false)
	if !d.lit() {
		t.Fatal("a dropout put the screen out")
	}
}

// The night ending does not light a screen that sleep or nobody at home still has out.
func TestTheNightEndingLeavesASleepingScreenOut(t *testing.T) {
	for name, over := range map[string]func(*testing.T, bool){"sleep": asleep, "away": gone} {
		t.Run(name, func(t *testing.T) {
			d := roomDisplay(t)
			d.on, d.nightDark = false, true // the night had put it out
			over(t, true)
			now := time.Now()
			d.frameAt(now, false, false, true)
			d.night(now.Add(time.Hour), false, voice.State{Phase: "idle"}) // no night hours: it is day
			if d.lit() {
				t.Fatal("lit by the night's end")
			}
			over(t, false)
			d.frameAt(now.Add(2*time.Hour), false, false, false)
			if !d.lit() {
				t.Fatal("not lit once that is over too")
			}
		})
	}
}

// pausingHost is the home view's host with a compositor that can be stopped, or not.
type pausingHost struct {
	*homeTestHost
	can bool
}

func (p *pausingHost) PausePanel(id string, pause bool) bool {
	p.calls = append(p.calls, "pause "+id+map[bool]string{true: " on", false: " off"}[pause])
	return p.can
}

// A home view goes dark with the screen: its compositor is stopped, and woken with the screen; one that
// cannot be stopped gives the panel back.
func TestAHomeViewIsDarkWithTheScreen(t *testing.T) {
	for _, can := range []bool{true, false} {
		t.Run(map[bool]string{true: "stopped", false: "taken back"}[can], func(t *testing.T) {
			roomDisplay(t)
			d, h, _ := homeDisplay(t)
			p := &pausingHost{homeTestHost: h, can: can}
			addonHost = func() screenHost { return p }
			d.up(h, "wall")
			h.said()
			if !d.panelFrame(time.Now(), "idle", false) {
				t.Fatal("the view does not have the screen")
			}
			asleep(t, true)
			kept := d.panelFrame(time.Now(), "idle", false)
			if d.lit() {
				t.Fatal("still lit")
			}
			if can {
				if !kept || !slices.Contains(p.calls, "pause wall on") {
					t.Fatalf("kept %v, calls %v", kept, p.calls)
				}
				asleep(t, false)
				d.panelFrame(time.Now(), "idle", false)
				if !d.lit() || !slices.Contains(p.calls, "pause wall off") {
					t.Fatalf("lit %v, calls %v", d.lit(), p.calls)
				}
				return
			}
			if kept || !slices.Contains(p.calls, "release-panel wall preempted") {
				t.Fatalf("kept %v, calls %v", kept, p.calls)
			}
		})
	}
}
