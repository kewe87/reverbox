//go:build reverbox && !dot && !spot && !panel

package all

import (
	"image"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/cast"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/snapcast"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tailscale"
)

// The Reverbox edition's list on the Show's own entities.

// never are what blueprints and Music Assistant look for on the device (feature/api/groups.go).
var never = []string{"alarm_stop", "sounding", "alarm_sounding", "timer_sounding", "sleep_timer",
	"phone", "phone_answer", "phone_hangup", "screen_night_mode", "speaker"}

// listed is the entities as the edition lists them on a device set as c: by object id, whether each is
// disabled by default.
func listed(c config.Config) map[string]bool {
	out := map[string]bool{}
	for _, e := range component.Profile(component.Default().Entities(), c) {
		out[e.Object()] = reflect.ValueOf(e).Elem().FieldByName("DisabledByDefault").Bool()
	}
	return out
}

func newDevice() config.Config {
	c := config.Defaults()
	config.ProfileDefaults(&c)
	return c
}

func want(t *testing.T, got map[string]bool, disabled bool, ids ...string) {
	t.Helper()
	for _, id := range ids {
		d, ok := got[id]
		switch {
		case !ok:
			t.Errorf("%s is not listed", id)
		case d != disabled:
			t.Errorf("%s disabled by default = %v, want %v", id, d, disabled)
		}
	}
}

var unused = []string{"weather_source", "radar_source", "screen_weather_animation", "dlna", "dlna_video",
	"slideshow_mode", "slideshow_interval", "immich_person", "calendar_popups", "screen_theme",
	"screen_font", "screen_clock_style", "lyrics", "radio_title", "screen_dashboard",
	"screen_call_button"}

func TestProfileNewDevice(t *testing.T) {
	got := listed(newDevice())
	want(t, got, true, unused...)
	want(t, got, false, "volume", "mic_mute", "weather_alerts", "screen_skin", "screen", "show_all_settings",
		"home_view")
	want(t, got, false, never...)
	for _, id := range []string{"snapcast", "snapcast_server", "snapcast_state", "cast", "cast_state",
		"spotify_connect", "tailscale", "tailscale_status", "setup_tailnet_only", "settings_sharing",
		"remote_api", "baby_monitor", "baby_monitor_listening", "baby_monitor_light", "tessera_screen"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s is listed, though not shipped", id)
		}
	}
	c := newDevice()
	if c.Home.WeatherEntity() != "" || c.Screen.HomeView != config.HomeViewBrowser {
		t.Errorf("new device: weather %q, home view %q", c.Home.WeatherEntity(), c.Screen.HomeView)
	}
}

// The edition has the whole telephone, calls between devices and SIP.
func TestProfileHasTheTelephone(t *testing.T) {
	want(t, listed(newDevice()), false, "phone", "phone_answer", "phone_hangup", "phone_ring_sound",
		"intercom_drop_in", "intercom_do_not_disturb", "intercom_auto_answer_delay", "phone_plain_sip")
	var actions []string
	for _, a := range component.Default().Actions() {
		actions = append(actions, a.Name)
	}
	for _, name := range []string{"intercom_call", "phone_account", "phone_call", "phone_contacts",
		"phone_answer", "phone_hangup"} {
		if !slices.Contains(actions, name) {
			t.Errorf("no %s action", name)
		}
	}
}

// Every entity of the features the edition keeps stays listed, and what the device uses stays enabled.
func TestProfileDeviceInUse(t *testing.T) {
	c := config.Defaults()
	c.Streaming.DLNA = true
	c.Dashboard.Mode = config.DashboardDrawn
	c.Screen.ClockStyle = "addon:jarvis"
	got := listed(c)
	want(t, got, false, "dlna", "dlna_video", "screen_dashboard", "screen_dashboard_view",
		"screen_clock_style", "weather_source")
	want(t, got, true, "slideshow_mode", "lyrics")
	for _, e := range component.Default().Entities() {
		if _, ok := got[e.Object()]; !ok && component.Shipped(e.Object()) {
			t.Errorf("%s is no longer listed", e.Object())
		}
	}
}

func TestProfileShowAllAndBack(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	relisted, reconnected := 0, 0
	t.Cleanup(component.Relist.Listen(func(struct{}) { relisted++ }))
	t.Cleanup(component.Reconnect.Listen(func(struct{}) { reconnected++ }))

	c := newDevice()
	for step, on := range []bool{true, false} {
		if err := component.SetShowAll(on); err != nil {
			t.Fatal(err)
		}
		if config.Get().Profile.ShowAll != on {
			t.Fatalf("saved %v, want %v", !on, on)
		}
		c.Profile = config.Get().Profile
		got := listed(c)
		want(t, got, !on, unused...)
		if _, ok := got["spotify_connect"]; ok {
			t.Error("show all brought back what is not shipped")
		}
		if relisted != step+1 || reconnected != step+1 {
			t.Errorf("reread %d and reconnected %d times, want %d", relisted, reconnected, step+1)
		}
	}
}

// A device another build saved with every service on starts this edition with those settings as they
// were, so they hold again on the way back, and what asks a part that is not started gets an answer.
func TestProfileSavedOnOfWhatIsNotShipped(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	for _, err := range []error{
		config.Set().Streaming().Spotify(true),
		config.Set().Cast().Enabled(true),
		config.Set().Snapcast().Enabled(true),
		config.Set().Tailscale().On(true),
		config.Set().SetupPage().TailnetOnly(true),
		config.Set().Tessera().On(true),
		config.Set().Dashboard().Mode(config.DashboardTessera),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	saved := config.Get()
	if m := dashboard.Get().Mode(); m != config.DashboardOff {
		t.Errorf("a saved Tessera dashboard shows as %q", m)
	}
	component.Default().Restore(config.Get())
	component.Default().Entities()

	// What the screen, the diagnostics and the Wi-Fi watch ask of them.
	c := cast.Get()
	c.SeenNames()
	c.Asking()
	c.AskID()
	c.Title()
	c.PairingShown()
	c.PairingLink()
	c.Draw(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	c.Decide(false)
	c.Stop()
	if snapcast.Get().Playing() {
		t.Error("Snapcast plays on an edition without it")
	}
	tailscale.Get().State()

	now := config.Get()
	for name, same := range map[string]bool{
		"streaming":  reflect.DeepEqual(saved.Streaming, now.Streaming),
		"cast":       reflect.DeepEqual(saved.Cast, now.Cast),
		"snapcast":   reflect.DeepEqual(saved.Snapcast, now.Snapcast),
		"tailscale":  reflect.DeepEqual(saved.Tailscale, now.Tailscale),
		"setup page": reflect.DeepEqual(saved.SetupPage, now.SetupPage),
		"tessera":    reflect.DeepEqual(saved.Tessera, now.Tessera),
		"dashboard":  reflect.DeepEqual(saved.Dashboard, now.Dashboard),
	} {
		if !same {
			t.Errorf("%s: the saved settings were changed", name)
		}
	}
	for _, c := range component.Default().All() {
		if slices.Contains([]string{"snapcast", "cast", "tailscale"}, c.Name()) {
			t.Errorf("%s is started", c.Name())
		}
	}
}

// Every id the list names is an entity of this build, so that a renamed one is noticed.
func TestProfileListNamesEntities(t *testing.T) {
	var ids []string
	for _, e := range component.Default().Entities() {
		ids = append(ids, e.Object())
	}
	for _, g := range component.ProfileList {
		for _, p := range g.Entities {
			if g.Removed {
				continue
			}
			if !slices.ContainsFunc(ids, func(id string) bool { return component.ProfileMatch([]string{p}, id) }) {
				t.Errorf("%s: no entity %s", g.Name, p)
			}
		}
		for _, id := range never {
			if component.ProfileMatch(g.Entities, id) {
				t.Errorf("%s names %s, which is never left out", g.Name, id)
			}
		}
		for _, r := range g.Rows {
			if strings.TrimSuffix(r, "*") == "" {
				t.Errorf("%s: a row pattern that takes every row", g.Name)
			}
		}
	}
}
