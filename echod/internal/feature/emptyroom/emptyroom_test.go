package emptyroom

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

const sensor = "binary_sensor.room"

// rig is a room in a world the test moves along.
type rig struct {
	r                  *Room
	clock              time.Time
	state              string
	cfg                config.Config
	busy, talking, cut bool
	changes            int
}

func newRig() *rig {
	g := &rig{clock: time.Unix(1_000_000, 0), state: "off"}
	g.cfg.Wake.IgnoreEmptyRoom = true
	g.cfg.Presence.Sensor = sensor
	g.r = newRoom(world{
		now:      func() time.Time { return g.clock },
		settings: func() config.Config { return g.cfg },
		state: func(entity string) string {
			if entity != sensor {
				return ""
			}
			return g.state
		},
		busy:    func() bool { return g.busy },
		talking: func() bool { return g.talking },
		cut:     func() bool { return g.cut },
		changed: func() { g.changes++ },
		// No mute here: mute_test.go has one.
		mutes:   func() bool { return false },
		byRoom:  func() bool { return false },
		forRoom: func(func() bool) {},
		needed:  func() string { return "" },
	})
	return g
}

// after moves the clock on and reports whether the room is then empty.
func (g *rig) after(d time.Duration) bool {
	g.clock = g.clock.Add(d)
	return g.r.Empty()
}

// emptied is a rig whose room has been empty since well past the wait.
func emptied(t *testing.T) *rig {
	t.Helper()
	g := newRig()
	g.r.Empty()
	if !g.after(time.Hour) {
		t.Fatal("an hour of off and the room is not empty")
	}
	return g
}

func TestEmptyAfterTheSensorHasSaidOffForTheWait(t *testing.T) {
	g := newRig()
	if g.r.Empty() || g.after(5*time.Minute-time.Second) {
		t.Fatal("empty before Empty room after")
	}
	if !g.after(time.Second) {
		t.Fatal("not empty after 5 minutes of off")
	}

	// Without a break: on in between starts the wait afresh.
	g.state = "on"
	g.r.Empty()
	g.state = "off"
	g.r.Empty()
	if g.after(4 * time.Minute) {
		t.Fatal("the wait did not start afresh after on")
	}

	g.cfg.Wake.EmptyRoomAfter = 1
	if !g.r.Empty() {
		t.Fatal("4 minutes of off is past a wait of 1")
	}
	g.cfg.Wake.EmptyRoomAfter = 30
	if g.after(20 * time.Minute) {
		t.Fatal("empty before a wait of 30")
	}
}

func TestOffOrUnnamedNeverEmpties(t *testing.T) {
	g := emptied(t)
	g.cfg.Wake.IgnoreEmptyRoom = false
	if g.r.Empty() {
		t.Fatal("empty with the switch off")
	}
	g.cfg.Wake.IgnoreEmptyRoom, g.cfg.Presence.Sensor = true, ""
	if g.after(time.Hour) {
		t.Fatal("empty with no sensor")
	}
}

// Anything but off is somebody there: a sensor that does not say, nothing said since the start, and no
// Home Assistant (which the world reports as nothing said).
func TestAnythingUnsureIsSomebodyThere(t *testing.T) {
	for _, state := range []string{"unavailable", "unknown", "", "on", "detected"} {
		g := newRig()
		g.state = state
		g.r.Empty()
		if g.after(24 * time.Hour) {
			t.Errorf("%q for a day counts as an empty room", state)
		}

		g = emptied(t)
		g.state = state
		if g.r.Empty() {
			t.Errorf("an empty room stays empty once the sensor says %q", state)
		}
		g.state = "off"
		if g.r.Empty() {
			t.Errorf("the wait did not start afresh after %q", state)
		}
	}
}

// No evaluate, no tick: the next word heard after the sensor says on is taken.
func TestOnListensAtOnce(t *testing.T) {
	g := emptied(t)
	g.state = "on"
	if g.r.Empty() {
		t.Fatal("still empty with the sensor on")
	}
}

func TestSomebodyUsingTheDeviceIsThere(t *testing.T) {
	g := emptied(t)
	g.busy = true
	if g.r.Empty() {
		t.Fatal("empty while a turn or a call is running")
	}
	g.busy = false

	// A button or a finger on the screen.
	g.r.Used()
	if g.r.Empty() || g.after(5*time.Minute-time.Second) {
		t.Fatal("empty within the wait of a button press")
	}
	if !g.after(time.Second) {
		t.Fatal("a button press keeps the room occupied past the wait")
	}

	// Something said to it: the wait runs from the end of the turn.
	g.r.turn(voice.State{Phase: "thinking", Heard: "what time is it"})
	g.clock = g.clock.Add(time.Minute)
	g.r.turn(voice.State{Phase: "idle"})
	if g.after(5*time.Minute-time.Second) || !g.after(time.Second) {
		t.Fatal("the wait does not run from the end of the turn somebody spoke in")
	}

	// A turn nobody answered, as a question asked into an empty room, is nobody.
	g.r.turn(voice.State{Phase: "listening"})
	g.r.turn(voice.State{Phase: "idle"})
	if !g.r.Empty() {
		t.Fatal("a turn nobody spoke in counts as somebody there")
	}

	// A call that is up.
	g.talking = true
	g.r.evaluate()
	g.talking = false
	if g.after(4 * time.Minute) {
		t.Fatal("empty within the wait of a call")
	}
}

// One log line a change, Listening for the wake word follows it and the mute, and the stream to Home
// Assistant is told once.
func TestEachChangeIsSaidOnce(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })

	g := newRig()
	check := func(listening bool, changes int, ignored, again int) {
		t.Helper()
		g.r.evaluate()
		g.r.evaluate()
		if g.r.listening.Get() != listening {
			t.Fatalf("Listening for the wake word = %v, want %v", g.r.listening.Get(), listening)
		}
		if g.changes != changes {
			t.Fatalf("told of %d changes, want %d", g.changes, changes)
		}
		if a, b := strings.Count(log.String(), "the room is empty"), strings.Count(log.String(), "listening again"); a != ignored || b != again {
			t.Fatalf("log lines: %d ignored, %d again; want %d and %d\n%s", a, b, ignored, again, log.String())
		}
	}
	check(true, 0, 0, 0)
	g.clock = g.clock.Add(5 * time.Minute)
	check(false, 1, 1, 0)
	g.state = "on"
	check(true, 2, 1, 1)

	// The microphones cut: not listening, and that is not the room's doing.
	g.cut = true
	check(false, 2, 1, 1)
}

// The settings from Home Assistant: the wait kept in its range, and the sensor an entity ID or nothing.
func TestSettingsFromHomeAssistant(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	g := newRig()
	g.r.Restore(config.Get())
	if g.r.ignore.Get() || g.r.after.Get() != 5 || g.r.sensor.Get() != "" {
		t.Fatalf("a new device: on %v, after %v, sensor %q", g.r.ignore.Get(), g.r.after.Get(), g.r.sensor.Get())
	}

	g.r.ignore.OnCommand(true)
	g.r.after.OnCommand(90)
	if c := config.Get(); !c.Wake.IgnoreEmptyRoom || c.Wake.EmptyRoomAfter != 60 || g.r.after.Get() != 60 {
		t.Fatalf("saved %+v, shown %v", c.Wake, g.r.after.Get())
	}
	g.r.after.OnCommand(0)
	if got := config.Get().Wake.EmptyRoomAfter; got != 1 {
		t.Fatalf("a wait of 0 saved as %d, want 1", got)
	}

	g.r.sensor.OnCommand(" Binary_Sensor.Office ")
	if got := config.Get().Presence.Sensor; got != "binary_sensor.office" {
		t.Fatalf("sensor saved as %q", got)
	}
	g.r.sensor.OnCommand("not an entity")
	if got := config.Get().Presence.Sensor; got != "binary_sensor.office" || g.r.sensor.Get() != got {
		t.Fatalf("after nonsense: saved %q, shown %q", got, g.r.sensor.Get())
	}
	g.r.sensor.OnCommand("")
	if got := config.Get().Presence.Sensor; got != "" {
		t.Fatalf("cleared, and still %q", got)
	}
}
