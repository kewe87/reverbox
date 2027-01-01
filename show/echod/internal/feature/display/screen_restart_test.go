//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
)

// What a restart does with the screen (presence_screen.go, restoreScreen).

// restarted is the daemon started again on the same saved state: nothing of the last run is left.
func restarted(t *testing.T, before *Display) *Display {
	t.Helper()
	awayDark.mu.Lock()
	awayDark.dark, awayDark.wasOn, awayDark.litAt, awayDark.why, awayDark.since = false, false, time.Time{}, presence.Nothing, time.Time{}
	awayDark.mu.Unlock()
	d := &Display{poke: before.poke, light: before.light, ceiling: 60}
	d.touchedAt = time.Now().Add(-time.Hour)
	d.viewAt = d.touchedAt
	d.restoreScreen(config.Get().Screen)
	return d
}

func emptyRoom(t *testing.T) (since *time.Time, blind *bool) {
	t.Helper()
	was := roomSees
	t.Cleanup(func() { roomSees = was })
	since, blind = new(time.Time), new(bool)
	roomSees = func(at time.Time) (time.Duration, bool, time.Duration, bool) {
		switch {
		case *blind:
			return 5 * time.Minute, false, 0, true
		case since.IsZero():
			return 5 * time.Minute, true, 0, false
		}
		return 5 * time.Minute, false, at.Sub(*since), false
	}
	return since, blind
}

// Out for nobody at home, switched off while already out, lit again on coming home: it was on, so it is
// on after a restart.
func TestARestartAfterComingHomeHasTheScreenOn(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	gone(t, true)
	d.frameAt(now, false, false, false)
	d.apply(false, 60, true)
	gone(t, false)
	d.frameAt(now.Add(time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("not lit on coming home")
	}
	if !restarted(t, d).lit() {
		t.Fatal("dark after a restart although it was on")
	}
}

func TestARestartWhileARuleHasTheScreenOut(t *testing.T) {
	for name, over := range map[string]func(*testing.T, bool){"sleep": asleep, "away": gone} {
		for _, switched := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: ", switched off while out"}[switched], func(t *testing.T) {
				d := roomDisplay(t)
				now := time.Now()
				over(t, true)
				d.frameAt(now, false, false, false)
				if switched {
					d.apply(false, 60, true)
				}
				d = restarted(t, d)
				if d.lit() {
					t.Fatal("lit by the restart")
				}
				d.frameAt(now.Add(time.Second), false, false, false)
				if d.lit() {
					t.Fatal("lit while it still holds")
				}
				over(t, false)
				d.frameAt(now.Add(time.Minute), false, false, false)
				if !d.lit() {
					t.Fatal("not lit once it is over")
				}
			})
		}
	}
}

func TestARestartWithAnEmptyRoom(t *testing.T) {
	d := roomDisplay(t)
	since, blind := emptyRoom(t)
	now := time.Now()
	d.frameAt(now.Add(-time.Hour), false, false, false)
	*since = now
	d.frameAt(now.Add(6*time.Minute), false, false, false)
	if d.lit() {
		t.Fatal("still lit with the room empty")
	}
	d = restarted(t, d)
	*blind = true // nothing heard of the room yet
	d.frameAt(now.Add(7*time.Minute), false, false, false)
	if d.lit() {
		t.Fatal("lit with nothing known of the room")
	}
	*blind, *since = false, time.Time{}
	d.frameAt(now.Add(8*time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("not lit for somebody")
	}
	if config.Get().Screen.RoomDark || !restarted(t, d).lit() {
		t.Fatal("dark after a restart although it was on")
	}
}

// Lit by a touch in the empty room, it was on: a restart has it on.
func TestARestartAfterATouchInAnEmptyRoom(t *testing.T) {
	d := roomDisplay(t)
	since, _ := emptyRoom(t)
	now := time.Now()
	d.frameAt(now.Add(-time.Hour), false, false, false)
	*since = now
	d.frameAt(now.Add(6*time.Minute), false, false, false)
	d.apply(true, 60, true)
	if !restarted(t, d).lit() {
		t.Fatal("dark after a restart although it was on")
	}
}

// Switched off by somebody: off after a restart, and coming home does not light it.
func TestARestartLeavesAScreenSomebodyTurnedOff(t *testing.T) {
	d := roomDisplay(t)
	now := time.Now()
	d.apply(false, 60, true)
	gone(t, true)
	d.frameAt(now, false, false, false)
	d = restarted(t, d)
	if d.lit() {
		t.Fatal("lit by the restart")
	}
	d.frameAt(now.Add(time.Second), false, false, false)
	gone(t, false)
	d.frameAt(now.Add(time.Minute), false, false, false)
	if d.lit() || restarted(t, d).lit() {
		t.Fatal("lit although somebody turned it off")
	}
}

// A screen turned off by hand, lit by a ring and put out again for sleep, an empty home or an empty
// room: a restart leaves it dark while that holds, and it is lit once it is over (#1464).
func TestARestartKeepsAScreenOutForAWhileDarkUntilItIsOver(t *testing.T) {
	relit := func(d *Display) {
		d.apply(false, 60, true) // by hand
		d.apply(true, 60, false) // the ring
	}
	for name, over := range map[string]func(*testing.T, bool){"sleep": asleep, "away": gone} {
		t.Run(name, func(t *testing.T) {
			d := roomDisplay(t)
			now := time.Now()
			relit(d)
			over(t, true)
			d.frameAt(now, false, false, false)
			if d.lit() {
				t.Fatal("still lit")
			}
			d = restarted(t, d)
			d.frameAt(now.Add(time.Second), false, false, false)
			if d.lit() {
				t.Fatal("lit by the restart while it still holds")
			}
			over(t, false)
			d.frameAt(now.Add(time.Minute), false, false, false)
			if !d.lit() {
				t.Fatal("not lit once it is over")
			}
		})
	}
	t.Run("empty room", func(t *testing.T) {
		d := roomDisplay(t)
		since, blind := emptyRoom(t)
		now := time.Now()
		relit(d)
		d.frameAt(now.Add(-time.Hour), false, false, false)
		*since = now
		d.frameAt(now.Add(6*time.Minute), false, false, false)
		if d.lit() {
			t.Fatal("still lit with the room empty")
		}
		d = restarted(t, d)
		*blind = true
		d.frameAt(now.Add(7*time.Minute), false, false, false)
		if d.lit() {
			t.Fatal("lit by the restart with nothing known of the room")
		}
		*blind, *since = false, time.Time{}
		d.frameAt(now.Add(8*time.Minute), false, false, false)
		if !d.lit() {
			t.Fatal("not lit for somebody")
		}
	})
}
