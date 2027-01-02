//go:build panel

package panelservice

import (
	"slices"
	"strings"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"
)

func ids(s *Service) []string {
	var got []string
	for _, e := range s.Entities() {
		got = append(got, e.(*esphome.Button).Base.ObjectID)
	}
	return got
}

func TestOnlyWhatTheAppCanDoIsOffered(t *testing.T) {
	var said []string
	relisted := 0
	s := build(func(line string) { said = append(said, line) }, func() { relisted++ })

	if got := ids(s); got != nil {
		t.Fatalf("buttons before the app said anything: %v", got)
	}
	s.Do(Reboot)

	s.appSays([]string{"can", "settings", "restart", "reload"})
	if want := []string{"reload_start_page", "restart_app"}; !slices.Equal(ids(s), want) {
		t.Fatalf("buttons %v, want %v", ids(s), want)
	}
	s.Do(Reboot) // not the device owner
	s.Do(Restart)
	if want := []string{"service restart"}; !slices.Equal(said, want) {
		t.Fatalf("asked the app %q, want %q", said, want)
	}

	s.appSays([]string{"can", "reload", "restart", "settings"}) // the same, on a reconnect
	if relisted != 1 {
		t.Fatalf("read again %d times for one change", relisted)
	}
	s.appSays([]string{"can", "settings", "restart", "reboot"})
	if want := []string{"restart_app", "restart_tablet"}; !slices.Equal(ids(s), want) || relisted != 2 {
		t.Fatalf("buttons %v after %d readings, want %v after 2", ids(s), relisted, want)
	}
}

func TestAPageCanBeOpenedFromHomeAssistant(t *testing.T) {
	var said []string
	s := build(func(line string) { said = append(said, line) }, func() {})
	s.OpenPage("/lovelace/kitchen") // an app that can't
	s.appSays([]string{"can", "settings", "restart"})
	if len(s.Entities()) != 1 {
		t.Fatalf("%d entities for an app with no start page", len(s.Entities()))
	}
	s.appSays([]string{"can", "settings", "restart", "reload", "open"})
	var page *esphome.Text
	for _, e := range s.Entities() {
		if x, ok := e.(*esphome.Text); ok {
			page = x
		}
	}
	if page == nil {
		t.Fatal("no Open page")
	}
	for _, refused := range []string{"", "/a b", "/a\nservice restart", "/" + strings.Repeat("a", 255)} {
		page.OnCommand(refused)
	}
	page.OnCommand("/lovelace/kitchen")
	page.OnCommand("http://192.0.2.1:8123/lovelace/0?kiosk")
	want := []string{"service open /lovelace/kitchen", "service open http://192.0.2.1:8123/lovelace/0?kiosk"}
	if !slices.Equal(said, want) {
		t.Fatalf("told the app %q, want %q", said, want)
	}
	if page.Get() != "" {
		t.Errorf("kept %q: a command is not a value", page.Get())
	}
}

func TestTheBatteryIsReportedOnlyWhereThereIsOne(t *testing.T) {
	relisted := 0
	s := build(func(string) {}, func() { relisted++ })
	if len(s.Entities()) != 0 {
		t.Fatal("battery sensors before the app reported a battery")
	}
	for _, bad := range []string{"", "50", "101 0", "-1 1", "x 0", "50 2"} {
		s.appSaysBattery(strings.Fields(bad))
	}
	if _, _, ok := s.Battery(); ok || relisted != 0 {
		t.Fatal("a line that says nothing was taken")
	}
	s.appSaysBattery([]string{"81", "1"})
	s.appSaysBattery([]string{"80", "0"})
	ents := s.Entities()
	if len(ents) != 2 || relisted != 1 {
		t.Fatalf("%d entities after %d readings, want 2 after 1", len(ents), relisted)
	}
	if l := ents[0].(*esphome.Sensor).Get(); l != 80 {
		t.Errorf("level %v", l)
	}
	if ents[1].(*esphome.BinarySensor).Get() {
		t.Error("charging after it stopped")
	}
}

func TestKioskCanBeLeftFromHomeAssistant(t *testing.T) {
	var said []string
	relisted := 0
	s := build(func(line string) { said = append(said, line) }, func() { relisted++ })

	s.appSaysKiosk([]string{"perhaps"})
	if len(s.Entities()) != 0 {
		t.Fatal("a kiosk switch with no app that has kiosk mode")
	}
	s.appSaysKiosk([]string{"on"})
	s.appSaysKiosk([]string{"off"})
	s.appSaysKiosk([]string{"on"})
	ents := s.Entities()
	if len(ents) != 1 || relisted != 1 {
		t.Fatalf("%d entities after %d readings, want the switch after 1", len(ents), relisted)
	}
	ents[0].(*esphome.Switch).OnCommand(false)
	if want := []string{"kiosk off"}; !slices.Equal(said, want) {
		t.Fatalf("told the app %q, want %q", said, want)
	}
}
