package emptyroom

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// muteRig is a rig with Mute the microphone in an empty room on, and a mute that behaves as
// feature/mute's ForRoom does (which its own tests hold it to): it never takes over a mute somebody chose.
type muteRig struct {
	*rig
	byRoom, byUser bool
	need           string
}

func newMuteRig() *muteRig {
	g := &muteRig{rig: newRig()}
	g.cfg.Wake.IgnoreEmptyRoom, g.cfg.Wake.MuteEmptyRoom = false, true
	g.r.mutes = func() bool { return true }
	g.r.byRoom = func() bool { return g.byRoom }
	g.r.needed = func() string { return g.need }
	g.r.forRoom = func(want func() bool) {
		on := want()
		g.byRoom = on && !g.byUser
	}
	return g
}

// pass moves the clock on and takes a look, as Run's tick does.
func (g *muteRig) pass(d time.Duration) bool {
	g.clock = g.clock.Add(d)
	g.r.evaluate()
	return g.byRoom
}

// cutRig is a mute rig whose room has muted.
func cutRig(t *testing.T) *muteRig {
	t.Helper()
	g := newMuteRig()
	g.pass(0)
	if !g.pass(time.Hour) || !g.r.mutedBy.Get() {
		t.Fatal("an hour of off and the microphones are live")
	}
	return g
}

func TestMutedAfterTheWaitAndOnlyWithTheSwitchOn(t *testing.T) {
	g := newMuteRig()
	if g.pass(0) || g.pass(5*time.Minute-time.Second) {
		t.Fatal("muted before Empty room after")
	}
	if !g.pass(time.Second) {
		t.Fatal("not muted after 5 minutes of off")
	}

	// Without the switch, as before: the wake word is overheard and the microphones are left alone.
	g = newMuteRig()
	g.cfg.Wake.IgnoreEmptyRoom, g.cfg.Wake.MuteEmptyRoom = true, false
	g.pass(0)
	if g.pass(time.Hour) || g.r.listening.Get() {
		t.Fatalf("muted %v, listening %v with Mute off", g.byRoom, g.r.listening.Get())
	}
}

// Each of these has the device hear again at the next look, with no time passing.
func TestInDoubtItHears(t *testing.T) {
	for name, change := range map[string]func(g *muteRig){
		"the sensor says on":        func(g *muteRig) { g.state = "on" },
		"the sensor is unavailable": func(g *muteRig) { g.state = "unavailable" },
		"the sensor is unknown":     func(g *muteRig) { g.state = "unknown" },
		"Home Assistant is gone":    func(g *muteRig) { g.state = "" },
		"no sensor is named":        func(g *muteRig) { g.cfg.Presence.Sensor = "" },
		"the switch is turned off":  func(g *muteRig) { g.cfg.Wake.MuteEmptyRoom = false },
		"a turn or a call":          func(g *muteRig) { g.busy = true },
		"a button or the screen":    func(g *muteRig) { g.r.Used() },
		"something needs the mics":  func(g *muteRig) { g.need = "the baby monitor" },
		"a turn is asked for":       func(g *muteRig) { g.r.Ask() },
		"the daemon stops":          func(g *muteRig) { stop(g.r) },
	} {
		g := cutRig(t)
		change(g)
		if name != "a turn is asked for" && name != "the daemon stops" {
			g.r.evaluate()
		}
		if g.byRoom {
			t.Errorf("%s: still muted", name)
		}
	}
}

// stop runs the room with its context over, as the daemon stopping does.
func stop(r *Room) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = r.Run(ctx)
}

// Nothing unsure ever mutes, however long it lasts.
func TestNothingUnsureMutes(t *testing.T) {
	for _, state := range []string{"unavailable", "unknown", "", "on"} {
		g := newMuteRig()
		g.state = state
		g.pass(0)
		if g.pass(24 * time.Hour) {
			t.Errorf("%q for a day muted", state)
		}
	}
}

func TestSomebodysMuteIsNotTheRooms(t *testing.T) {
	g := newMuteRig()
	g.byUser = true
	g.pass(0)
	if g.pass(time.Hour) || g.r.mutedBy.Get() {
		t.Fatal("the room took somebody's mute as its own")
	}
}

// What needed the microphones keeps them for a moment after, so the gap before an answer's turn does not
// cut them, and then the room mutes again.
func TestTheMicrophonesAreLeftAloneForAMomentAfterTheyWereNeeded(t *testing.T) {
	g := cutRig(t)
	g.need = "a conversation"
	g.pass(time.Second)
	g.need = ""
	if g.pass(settle - time.Second) {
		t.Fatal("muted again at once")
	}
	if !g.pass(time.Second) {
		t.Fatal("never muted again")
	}
}

// The button or a switch that brought them back: they stay live until the wait is over again, or the room
// has been occupied and empty since.
func TestBroughtBackBySomebody(t *testing.T) {
	g := cutRig(t)
	g.r.Used()
	if g.pass(0) || g.pass(5*time.Minute-time.Second) {
		t.Fatal("muted within the wait of a press")
	}
	if !g.pass(time.Second) {
		t.Fatal("not muted once the wait ran out again")
	}

	g.r.Used()
	g.pass(0)
	g.state = "on"
	g.pass(time.Minute)
	g.state = "off"
	g.pass(0)
	if g.pass(5*time.Minute - time.Second) {
		t.Fatal("muted before the room had been empty for the wait")
	}
	if !g.pass(time.Second) {
		t.Fatal("not muted after it was occupied and empty again")
	}
}

func TestTheMuteIsOfferedOnlyWhereItCanBeGivenBack(t *testing.T) {
	g := newMuteRig()
	offered := func() (n int) {
		for _, e := range g.r.Entities() {
			if e == esphome.Entity(g.r.mute) || e == esphome.Entity(g.r.mutedBy) {
				n++
			}
		}
		return n
	}
	if offered() != 2 || !g.r.CanMute() {
		t.Fatal("not offered where software can give the microphones back")
	}
	g.r.mutes = func() bool { return false }
	if offered() != 0 || g.r.CanMute() {
		t.Fatal("offered where it cannot")
	}
}

func TestTheMuteSwitchIsSaved(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	g := newMuteRig()
	g.r.Restore(config.Get())
	if g.r.mute.Get() {
		t.Fatal("a new device mutes an empty room")
	}
	g.r.mute.OnCommand(true)
	if !config.Get().Wake.MuteEmptyRoom || !g.r.mute.Get() {
		t.Fatal("not saved")
	}
	g.r.mute.OnCommand(false)
	if config.Get().Wake.MuteEmptyRoom || g.r.mute.Get() {
		t.Fatal("not saved off")
	}
}

// The settings that have the microphones listening all the time keep them, whether or not anybody is
// listening yet.
func TestSettingsThatListenKeepTheMicrophones(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	if got := needed(); got != "" {
		t.Fatalf("a new device: kept on for %q", got)
	}
	for name, set := range map[string]func(bool) error{
		"the baby monitor":         config.Set().Security().Baby,
		"the ambient noise sensor": config.Set().Microphone().Noise,
		"the clap gesture":         config.Set().Microphone().Claps,
	} {
		if err := set(true); err != nil {
			t.Fatal(err)
		}
		if got := needed(); got != name {
			t.Errorf("kept on for %q, want %q", got, name)
		}
		if err := set(false); err != nil {
			t.Fatal(err)
		}
	}
}
