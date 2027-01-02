//go:build !dot && !spot

package display

import (
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// awakeHost is the home view's host, with the view's page asking or not.
type awakeHost struct {
	*homeTestHost
	asks bool
}

func (h *awakeHost) PanelAwake() bool { return h.asks }

// awakeRig is a lit screen by day with the home view "wall" on it, untouched for an hour, in a room a
// Presence sensor says is empty from now on, the screen going out five minutes after that.
func awakeRig(t *testing.T) (*Display, *awakeHost, time.Time) {
	t.Helper()
	roomDisplay(t) // a config of its own, and the room's state cleared
	d, h, _ := homeDisplay(t)
	a := &awakeHost{homeTestHost: h}
	addonHost = func() screenHost { return a } // homeDisplay puts the old one back
	d.up(h, "wall")
	h.said()
	now := time.Now()
	was := roomSees
	t.Cleanup(func() { roomSees = was })
	roomSees = func(at time.Time) (time.Duration, bool, time.Duration, bool) {
		return 5 * time.Minute, false, max(at.Sub(now), 0), false
	}
	return d, a, now
}

// frames has the home view's frames run from one offset of now to another, one a minute.
func (d *Display) frames(now time.Time, from, to time.Duration) {
	for at := from; at <= to; at += time.Minute {
		d.panelFrame(now.Add(at), "idle", false)
	}
}

func (d *Display) dimmed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.idleDimmed
}

// An awake page keeps the screen lit in an empty room; once it stops, the room's wait starts from there.
func TestAnAwakeViewStaysLitInAnEmptyRoom(t *testing.T) {
	d, h, now := awakeRig(t)
	h.asks = true
	d.frames(now, 0, 30*time.Minute)
	if !d.lit() {
		t.Fatal("out under an awake page")
	}
	h.asks = false
	d.frames(now, 31*time.Minute, 33*time.Minute)
	if !d.lit() {
		t.Fatal("out without its wait")
	}
	d.frames(now, 34*time.Minute, 37*time.Minute)
	if d.lit() {
		t.Fatal("still lit, the page no longer asking")
	}
	d, _, now = awakeRig(t)
	d.frames(now, 0, 6*time.Minute)
	if d.lit() {
		t.Fatal("without an awake page the empty room kept the screen")
	}
}

func TestAnAwakeViewIsNotDimmed(t *testing.T) {
	d, h, now := awakeRig(t)
	roomSees = func(time.Time) (time.Duration, bool, time.Duration, bool) { return 0, false, 0, false }
	must(t, config.Set().Screen().DimAfterMinutes(5))
	h.asks = true
	d.frames(now, 0, 20*time.Minute)
	if d.dimmed() {
		t.Fatal("dimmed under an awake page")
	}
	h.asks = false
	d.frames(now, 21*time.Minute, 24*time.Minute)
	if d.dimmed() {
		t.Fatal("dimmed before the idle wait was over")
	}
	d.frames(now, 25*time.Minute, 26*time.Minute)
	if !d.dimmed() {
		t.Fatal("not dimmed once it was")
	}
	h.asks = true
	d.frames(now, 27*time.Minute, 27*time.Minute)
	if d.dimmed() {
		t.Fatal("an awake page left it dimmed")
	}
}

// A person asking for the screen to be dim or off has it, awake page or not.
func TestAPersonComesBeforeAnAwakeView(t *testing.T) {
	d, h, now := awakeRig(t)
	h.asks = true
	d.frames(now, 0, 0)
	d.dimScreen()
	d.frames(now, time.Minute, 3*time.Minute)
	if !d.dimmed() {
		t.Fatal("Dim screen was not carried out")
	}
	d.apply(false, 60, true)
	d.frames(now, 4*time.Minute, 6*time.Minute)
	if d.lit() {
		t.Fatal("a screen switched off was lit for the page")
	}
}

// Sleep, nobody home and the night come first.
func TestSleepAwayAndTheNightComeBeforeAnAwakeView(t *testing.T) {
	for name, over := range map[string]func(*testing.T, bool){"sleep": asleep, "nobody home": gone} {
		t.Run(name, func(t *testing.T) {
			d, h, now := awakeRig(t)
			h.asks = true
			d.frames(now, 0, time.Minute)
			over(t, true)
			d.frames(now, 2*time.Minute, 2*time.Minute)
			if d.lit() {
				t.Fatal("lit under an awake page")
			}
		})
	}
	t.Run("night", func(t *testing.T) {
		d, h, now := awakeRig(t)
		h.asks = true
		nightNowOn(t, true)
		if d.panelNightOut() { // dark with the view behind it
			if d.panelFrame(now, "idle", false); d.lit() {
				t.Fatal("the view kept the screen lit into the night")
			}
			return
		}
		if d.panelFrame(now, "idle", false) {
			t.Fatal("the view kept the screen into the night")
		}
		if said := h.said(); !strings.Contains(said, "release-panel wall night") {
			t.Fatalf("the host was told %q", said)
		}
	})
}

// Three hours after the last touch, or after the asking began where that is later, it holds no more; a
// short gap in the asking does not start that anew, a long one does.
func TestAnAwakeViewHoldsThreeHoursUntouched(t *testing.T) {
	d, h, now := awakeRig(t)
	h.asks = true
	d.touchedAt = now.Add(-4 * time.Hour)
	// run asks each minute from one offset to another and reports the first at which it did not hold.
	run := func(from, to time.Duration) time.Duration {
		for at := from; at <= to; at += time.Minute {
			if !d.viewAwake(now.Add(at)) {
				return at
			}
		}
		return 0
	}
	if at := run(0, 4*time.Hour); at != 3*time.Hour {
		t.Fatalf("held until %v", at)
	}
	d.touchedAt = now.Add(3 * time.Hour)
	if at := run(3*time.Hour+time.Minute, 4*time.Hour); at != 0 {
		t.Fatalf("not held at %v after a touch", at)
	}
	d.touchedAt = now.Add(-4 * time.Hour)
	h.asks = false
	d.viewAwake(now.Add(4*time.Hour + time.Minute))
	h.asks = true
	if d.viewAwake(now.Add(4*time.Hour + 2*time.Minute)) {
		t.Fatal("a gap of two minutes started the three hours anew")
	}
	if !d.viewAwake(now.Add(4*time.Hour + 10*time.Minute)) {
		t.Fatal("asked afresh after a long gap, it did not hold")
	}
}
