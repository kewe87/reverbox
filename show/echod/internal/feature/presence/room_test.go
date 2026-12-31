//go:build !dot

package presence

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/hastate"
)

// fresh is a device with nothing set and Home Assistant connected.
func fresh(t *testing.T) *entities {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	was := haConnected
	haConnected = func() bool { return true }
	t.Cleanup(func() { haConnected = was })
	r := rooms()
	r.mu.Lock()
	r.said, r.emptySince, r.awaySince = unknown, time.Time{}, time.Time{}
	r.mu.Unlock()
	return r
}

// says has Home Assistant send entity's state.
func says(t *testing.T, entity, state string) {
	t.Helper()
	err := hastate.Get().Handle(context.Background(), nil, &api.HomeAssistantStateResponse{EntityId: entity, State: state})
	if err != nil {
		t.Fatal(err)
	}
}

func set(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAtHomeReadsEveryKindOfEntity(t *testing.T) {
	for _, c := range []struct {
		entity, state string
		want          reading
	}{
		{"person.a", "home", yes}, {"person.a", "not_home", no}, {"person.a", "Office", no},
		{"device_tracker.phone", "home", yes}, {"device_tracker.phone", "not_home", no}, {"device_tracker.phone", "Gym", no},
		{"group.all", "home", yes}, {"group.all", "not_home", no}, {"group.lights", "on", yes}, {"group.lights", "off", no},
		{"zone.home", "0", no}, {"zone.home", "1", yes}, {"zone.home", "3", yes},
		{"binary_sensor.home", "on", yes}, {"binary_sensor.home", "off", no},
		{"person.a", "unavailable", unknown}, {"person.a", "unknown", unknown}, {"person.a", "", unknown},
		{"zone.home", "unavailable", unknown}, {"binary_sensor.home", "unavailable", unknown},
		{"binary_sensor.home", "nonsense", unknown}, {"sensor.count", "nan", unknown},
	} {
		if got := atHome(c.entity, c.state); got != c.want {
			t.Errorf("atHome(%s, %q) = %d, want %d", c.entity, c.state, got, c.want)
		}
	}
}

// Nobody at home counts only after awayWait, somebody at once, and an entity that does not say
// changes nothing either way.
func TestNobodyAtHomeAfterTheWait(t *testing.T) {
	for _, c := range []struct{ entity, home, away string }{
		{"person.one", "home", "not_home"}, {"device_tracker.one", "home", "Office"}, {"group.one", "home", "not_home"},
		{"zone.home", "2", "0"}, {"binary_sensor.one", "on", "off"},
	} {
		t.Run(c.entity, func(t *testing.T) {
			r := fresh(t)
			set(t, config.Set().Presence().HomeSensor(c.entity))
			start := time.Now()
			says(t, c.entity, c.away)
			r.evaluate(start)
			r.evaluate(start.Add(awayWait - time.Second))
			if Override() != Nothing {
				t.Fatal("away before the wait was over")
			}
			says(t, c.entity, "unavailable") // a dropout does not start the wait again, nor end it
			r.evaluate(start.Add(awayWait - time.Second))
			says(t, c.entity, c.away)
			r.evaluate(start.Add(awayWait))
			if Override() != NobodyHome {
				t.Fatal("not away after the wait")
			}
			for _, silent := range []string{"unavailable", "unknown", ""} {
				says(t, c.entity, silent)
				r.evaluate(start.Add(awayWait + time.Minute))
				if Override() != NobodyHome {
					t.Fatalf("%q ended the absence", silent)
				}
			}
			says(t, c.entity, c.home)
			r.evaluate(start.Add(awayWait + 2*time.Minute))
			if Override() != Nothing {
				t.Fatal("still away with somebody home")
			}
		})
	}
}

func TestADropoutIsNeverLeaving(t *testing.T) {
	r := fresh(t)
	set(t, config.Set().Presence().HomeSensor("person.two"))
	start := time.Now()
	for _, silent := range []string{"unavailable", "unknown", ""} {
		says(t, "person.two", silent)
		r.evaluate(start)
		r.evaluate(start.Add(time.Hour))
		if Override() != Nothing {
			t.Fatalf("%q counted as away", silent)
		}
	}
}

// Sleep holds through a dropout and a restart, so that neither turns a camera on; clearing the setting
// wakes.
func TestSleepKeepsWhatWasLastSaid(t *testing.T) {
	r := fresh(t)
	path := filepath.Join(t.TempDir(), "state.json")
	config.Use(path)
	var told []bool
	stop := config.SleepChanged.Listen(func(v bool) { told = append(told, v) })
	defer stop()
	set(t, config.Set().Presence().SleepSensor("binary_sensor.sleep"))
	says(t, "binary_sensor.sleep", "on")
	r.evaluate(time.Now())
	if !config.Asleep() || Override() != Sleeping {
		t.Fatal("not asleep")
	}
	for _, silent := range []string{"unavailable", "unknown", ""} {
		says(t, "binary_sensor.sleep", silent)
		r.evaluate(time.Now())
		if !config.Asleep() {
			t.Fatalf("%q woke the device", silent)
		}
	}
	config.Use(path) // a restart: the settings are read anew, and Home Assistant has said nothing yet
	if !config.Asleep() {
		t.Fatal("a restart woke the device")
	}
	says(t, "binary_sensor.sleep", "off")
	r.evaluate(time.Now())
	if config.Asleep() {
		t.Fatal("still asleep")
	}
	says(t, "binary_sensor.sleep", "on")
	r.evaluate(time.Now())
	set(t, config.Set().Presence().SleepSensor(""))
	if config.Asleep() {
		t.Fatal("asleep with no Sleep sensor")
	}
	if want := []bool{true, false, true, false}; len(told) != len(want) || told[0] != true || told[1] != false || told[3] != false {
		t.Fatalf("told %v, want %v", told, want)
	}
}

func TestSleepStandsOverNobodyHome(t *testing.T) {
	r := fresh(t)
	set(t, config.Set().Presence().HomeSensor("person.three"))
	set(t, config.Set().Presence().SleepSensor("binary_sensor.sleep2"))
	start := time.Now()
	says(t, "person.three", "not_home")
	says(t, "binary_sensor.sleep2", "on")
	r.evaluate(start)
	r.evaluate(start.Add(awayWait))
	if Override() != Sleeping {
		t.Fatalf("Override = %q, want sleep first", Override())
	}
	says(t, "binary_sensor.sleep2", "off")
	r.evaluate(start.Add(awayWait))
	if Override() != NobodyHome {
		t.Fatalf("Override = %q, want nobody at home after waking", Override())
	}
}

// With no entity set, the room is the camera's alone, as it was.
func TestNoSensorIsTheCameraAlone(t *testing.T) {
	r := fresh(t)
	r.evaluate(time.Now())
	after, present, empty, blind := Room(time.Now())
	if after != ScreenOffAfter() || present != Present() || empty != EmptyFor(time.Now()) || blind != Blind() {
		t.Fatalf("Room = %v %v %v %v, not the camera's", after, present, empty, blind)
	}
	if after != 0 || Override() != Nothing {
		t.Fatalf("an unset device goes dark: after %v, override %q", after, Override())
	}
}

func TestThePresenceSensorCountsItsMinutes(t *testing.T) {
	r := fresh(t)
	set(t, config.Set().Presence().Sensor("binary_sensor.room"))
	start := time.Now()
	says(t, "binary_sensor.room", "on")
	r.evaluate(start)
	after, present, empty, blind := Room(start.Add(time.Hour))
	if !present || empty != 0 || blind || after != 5*time.Minute {
		t.Fatalf("occupied: %v %v %v %v", after, present, empty, blind)
	}
	says(t, "binary_sensor.room", "off")
	r.evaluate(start)
	if _, present, empty, _ := Room(start.Add(4 * time.Minute)); present || empty != 4*time.Minute {
		t.Fatalf("after 4 minutes: present %v, empty %v", present, empty)
	}
	for _, silent := range []string{"unavailable", "unknown", ""} {
		says(t, "binary_sensor.room", silent)
		r.evaluate(start.Add(4 * time.Minute))
		if _, present, empty, blind := Room(start.Add(time.Hour)); present || empty != 0 || !blind {
			t.Fatalf("%q: present %v, empty %v, blind %v", silent, present, empty, blind)
		}
	}
	// Back to off: the count starts again.
	says(t, "binary_sensor.room", "off")
	r.evaluate(start.Add(10 * time.Minute))
	if _, _, empty, _ := Room(start.Add(11 * time.Minute)); empty != time.Minute {
		t.Fatalf("empty %v after coming back, want a minute", empty)
	}
	haConnected = func() bool { return false }
	r.evaluate(start.Add(20 * time.Minute))
	if _, _, empty, blind := Room(start.Add(time.Hour)); empty != 0 || !blind {
		t.Fatalf("without Home Assistant: empty %v, blind %v", empty, blind)
	}
}

// Gestures and motion stop while asleep, and the switches keep what they were set to.
func TestSleepStopsTheWatching(t *testing.T) {
	fresh(t)
	was := cameraThere
	cameraThere = func() bool { return true }
	t.Cleanup(func() { cameraThere = was })
	for name, switchOn := range map[string]func() error{
		"motion":   func() error { return config.Set().Presence().On(true) },
		"gestures": func() error { return config.Set().Presence().Gestures(true) },
	} {
		config.Use(filepath.Join(t.TempDir(), "state.json"))
		set(t, switchOn())
		before := config.Get().Presence
		if !On() {
			t.Fatalf("%s: not watching", name)
		}
		set(t, config.Set().Presence().SleepSensor("binary_sensor.sleep3"))
		set(t, config.Set().Presence().Asleep(true))
		if On() {
			t.Errorf("%s: watching while asleep", name)
		}
		set(t, config.Set().Presence().Asleep(false))
		after := config.Get().Presence
		if !On() || after.On != before.On || after.Gestures != before.Gestures || after.Person != before.Person {
			t.Errorf("%s: after waking %+v, before %+v", name, after, before)
		}
	}
}

// The proximity sensor is under the same sleep rule as the camera.
func TestSleepStopsTheProximitySensor(t *testing.T) {
	fresh(t)
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	set(t, config.Set().Presence().On(true))
	if !nearWanted() {
		t.Fatal("not wanted while awake")
	}
	set(t, config.Set().Presence().SleepSensor("binary_sensor.sleep4"))
	set(t, config.Set().Presence().Asleep(true))
	if nearWanted() {
		t.Error("wanted while asleep")
	}
}

func TestOnlyAnEntityIDIsTaken(t *testing.T) {
	r := fresh(t)
	r.sleepTxt.OnCommand(" Binary_Sensor.Sleep ")
	if got := config.Get().Presence.SleepSensor; got != "binary_sensor.sleep" {
		t.Fatalf("SleepSensor = %q", got)
	}
	r.sleepTxt.OnCommand("not an entity")
	if got := config.Get().Presence.SleepSensor; got != "binary_sensor.sleep" {
		t.Fatalf("SleepSensor = %q after nonsense", got)
	}
	r.sleepTxt.OnCommand("")
	if got := config.Get().Presence.SleepSensor; got != "" {
		t.Fatalf("SleepSensor = %q after clearing", got)
	}
}
