//go:build reverbox

package component

import (
	"log/slog"
	"reflect"
	"slices"
	"strings"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The Reverbox edition's one list: what it leaves out of the image and what it keeps out of sight.
//
// A group that is not shipped is gone everywhere: its component is not started, and its entities,
// screen rows and setup page cards are never shown.
//
// A group that is only hidden keeps its code. While nobody uses it and "Show all settings" is off, its
// rows and cards are not drawn and its entities are listed disabled by default. Home Assistant reads
// that only as it first adds an entity: one it already knows stays as it was, so nothing an automation
// names goes away. A group in use stays in sight.
//
// Never listed here, whatever the group: what blueprints and Music Assistant look for on the device
// (feature/api/groups.go).
//
// The parts that are not linked into the program at all are those component/all/all_reverbox.go does not
// import; other hardware's (the Dot's clock display, ultrasound, the Zigbee radio) has no line here.

// ProfileGroup is one line of the list.
type ProfileGroup struct {
	Name string
	// Removed is not shipped, rather than hidden.
	Removed bool
	// Components are not started (Removed only).
	Components []string
	// Entities are object ids; one ending in * takes every id that begins so. The first group that
	// matches decides.
	Entities []string
	// Rows are the screen's settings rows, with * as for Entities.
	Rows []string
	// Cards are the setup page's sections.
	Cards []string
	// CSS selects fields inside a card that stays, as selectors under it.
	CSS []string
	// InUse is whether the device already relies on the group; nil is never.
	InUse func(config.Config) bool
}

// ProfileList is the list.
var ProfileList = []ProfileGroup{
	{Name: "spotify", Removed: true,
		Entities: []string{"spotify_connect"},
		Rows:     []string{"spotify"},
		CSS:      []string{"#sec-streaming p:has(input[name=spotify])", "#sec-streaming .spotifyonly"}},
	{Name: "tailscale", Removed: true,
		Components: []string{"tailscale"},
		Entities:   []string{"tailscale", "tailscale_status", "setup_tailnet_only"},
		Rows:       []string{"tailscale"},
		Cards:      []string{"tailscale", "tailnetonly"}},
	{Name: "snapcast", Removed: true,
		Components: []string{"snapcast"},
		Entities:   []string{"snapcast", "snapcast_server", "snapcast_state"}},
	{Name: "cast", Removed: true,
		Components: []string{"cast"},
		Entities:   []string{"cast", "cast_state"},
		Rows:       []string{"cast", "castpair"}},
	// Settings copied and kept in step between the devices of a house.
	{Name: "share", Removed: true,
		Components: []string{"settings sharing"},
		Entities:   []string{"settings_sharing"}},
	// The HTTP API for scripts that are not Home Assistant.
	{Name: "remote", Removed: true,
		Components: []string{"remote api"},
		Entities:   []string{"remote_api"},
		Rows:       []string{"remoteapi"}},
	{Name: "baby", Removed: true,
		Components: []string{"baby monitor"},
		Entities:   []string{"baby_monitor", "baby_monitor_listening", "baby_monitor_light"},
		Rows:       []string{"baby"},
		Cards:      []string{"baby"}},
	// Amazon's Echo Wall Clock.
	{Name: "wallclock", Removed: true,
		Components: []string{"wall clock"},
		Entities:   []string{"wall_clock", "wall_clock_*"},
		Cards:      []string{"wallclock"}},
	// What was left of the built-in NetBird client; its add-on brings its own.
	{Name: "netbird", Removed: true,
		Components: []string{"netbird"},
		Cards:      []string{"netbird"}},
	// Answering without Home Assistant: the direct pipeline and realtime voice (config.DirectBuilt).
	{Name: "direct", Removed: true,
		Cards: []string{"brain", "realtime"}},
	// The page of buttons for OBS Studio and a computer's agent.
	{Name: "deck", Removed: true,
		Cards: []string{"deck"}},

	// The device's own weather on its screen. Weather alerts are not part of it.
	{Name: "weather",
		Entities: []string{"weather_source", "radar_source", "screen_weather_animation",
			"screen_weather_position", "slideshow_weather_art_mode"},
		Rows: []string{"weather", "weatherfx", "weatherart", "weatherpos", "radarsrc"},
		CSS: []string{"#sec-screen label[for=art]", "#sec-screen #art", "#sec-screen #art+p.note",
			"#sec-screen label[for=weatherpage]", "#sec-screen #weatherpage",
			"#sec-screen input[name=was_weatherpage]+p.note"},
		InUse: func(c config.Config) bool {
			return c.Home.WeatherEntity() != "" || c.Home.Slideshow.WeatherArtMode() != ""
		}},
	{Name: "dlna",
		Entities: []string{"dlna", "dlna_video"},
		Rows:     []string{"dlna"},
		CSS:      []string{"#sec-streaming p:has(input[name=dlna])"},
		InUse:    func(c config.Config) bool { return c.Streaming.DLNA }},
	{Name: "slideshow",
		Entities: []string{"slideshow_*", "immich_*"},
		Rows: []string{"slideshow", "photofolder", "photoevery", "shuffle", "subfolders", "wholephoto",
			"photopairs", "photocaption", "photocountdown", "immichfav"},
		Cards: []string{"immich", "photos"},
		// The photo source is the screen card's last part, from its heading on.
		CSS: []string{"#sec-screen label[for=slideshow]", "#sec-screen #slideshow", "#sec-screen .saveronly",
			"#sec-screen h4", "#sec-screen h4~*"},
		InUse: func(c config.Config) bool { return c.Home.Slideshow.Mode != "" }},
	{Name: "calendar",
		Entities: []string{"calendar_*"},
		Rows:     []string{"calendars", "calpop*", "cal_*"},
		Cards:    []string{"calendar-look", "calendars", "calendar"},
		InUse: func(c config.Config) bool {
			return len(c.Calendar.Sources) > 0 || len(c.Calendar.Links) > 0 || c.Calendar.Popups
		}},
	// Choosing an add-on as the home screen is a Clock style (display/addon_panelhome.go).
	{Name: "homeview",
		Entities: []string{"screen_clock_style"},
		Rows:     []string{"clockstyle"},
		CSS:      []string{"#sec-screen label[for=clockstyle]", "#sec-screen #clockstyle"},
		InUse: func(c config.Config) bool {
			return strings.HasPrefix(c.Screen.ClockStyle, "addon:") || HomeViewsOffered != nil && HomeViewsOffered()
		}},
	{Name: "looks",
		Entities: []string{"screen_clock_style_swipe", "screen_clock_position", "screen_date_color",
			"screen_glance_chip_size", "screen_glance_with_music", "screen_theme", "screen_light_theme",
			"screen_theme_mode", "screen_font"},
		Rows: []string{"theme", "colors", "font", "stylecycle", "clockpos", "datecolor", "glancesize",
			"glancemusic"},
		Cards: []string{"themes", "fonts"},
		CSS: []string{"#sec-screen label[for=font]", "#sec-screen #font",
			"#sec-screen input[name=font_count]+p.note", "#sec-screen p:has(input[name=stylecycle])",
			"#sec-screen .cycleonly", "#sec-screen p:has(input[name=swipe])", "#sec-screen label:has(+.swipe-list)",
			"#sec-screen .swipe-list", "#sec-screen .swipe-list+p.note", "#sec-screen .worldonly"},
		InUse: looksChosen},
	{Name: "lyrics",
		Entities: []string{"lyrics"},
		Rows:     []string{"lyrics"},
		InUse:    func(c config.Config) bool { return c.Home.Lyrics }},
	{Name: "radio",
		Entities: []string{"radio_station", "radio_artist", "radio_title"},
		Cards:    []string{"stations"},
		InUse: func(c config.Config) bool {
			r := c.Home.Radio
			return len(r.Own) > 0 || len(r.Stations) > 0 || r.Service != ""
		}},
	{Name: "dashboard",
		Entities: []string{"screen_dashboard*"},
		Cards:    []string{"dashpanel", "dashboard"},
		InUse:    func(c config.Config) bool { return c.Dashboard.Mode != config.DashboardOff }},
	{Name: "tessera", Removed: true,
		Components: []string{"tessera screen"},
		Entities:   []string{"tessera_screen"}},
	// The switch that keeps the setup page off the home network, while it is saved on: with no VPN in
	// the image the page is closed then (feature/web), and this is where it is turned off.
	{Name: "tailnetonly",
		Rows:  []string{"setuptailnet"},
		InUse: func(c config.Config) bool { return c.SetupPage.TailnetOnly }},
	{Name: "callbutton",
		Entities: []string{"screen_call_button"},
		Rows:     []string{"callbutton"},
		InUse:    func(c config.Config) bool { return c.Screen.CallButton }},
}

// looksChosen is whether somebody has chosen a look of their own, one of the looks group's settings.
// The theme every device starts with is not a choice.
func looksChosen(c config.Config) bool {
	s := c.Screen
	return s.Theme != "" && s.Theme != config.DefaultTheme || s.LightTheme != "" || s.ThemeMode != "" ||
		s.Font != "" || s.ClockPosition != "" || s.DateColor != "" || s.GlanceChipSize != "" ||
		s.GlanceWithMusic != "" || s.NoStyleSwipe || len(s.SwipeOrder) > 0 || len(s.SwipeExclude) > 0 ||
		s.StyleCycleOn || len(s.WorldClocks) > 0
}

// ProfileShowsAll has every group that is shipped in sight, whatever the settings say. It is for the
// tests of the features themselves, which look for their rows and cards on a device that uses none.
var ProfileShowsAll bool

// hidden is whether g is out of sight on a device set as c.
func (g ProfileGroup) hidden(c config.Config) bool {
	return g.Removed || !ProfileShowsAll && !c.Profile.ShowAll && (g.InUse == nil || !g.InUse(c))
}

// ProfileHidden are the groups out of sight on a device set as c.
func ProfileHidden(c config.Config) []ProfileGroup {
	var out []ProfileGroup
	for _, g := range ProfileList {
		if g.hidden(c) {
			out = append(out, g)
		}
	}
	return out
}

// ProfileHides is whether the group is out of sight now.
func ProfileHides(name string) bool {
	c := config.Get()
	return slices.ContainsFunc(ProfileList, func(g ProfileGroup) bool { return g.Name == name && g.hidden(c) })
}

// ProfileMatch is whether id is one of the list's ids.
func ProfileMatch(ids []string, id string) bool {
	return slices.ContainsFunc(ids, func(p string) bool {
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			return strings.HasPrefix(id, prefix)
		}
		return p == id
	})
}

// Profile is ents as this edition lists them: those not shipped left out, those out of sight disabled
// by default. It writes into the entities, so like api.Group it is for when no connection is reading.
func Profile(ents []esphome.Entity, c config.Config) []esphome.Entity {
	out := make([]esphome.Entity, 0, len(ents))
	for _, e := range ents {
		i := slices.IndexFunc(ProfileList, func(g ProfileGroup) bool { return ProfileMatch(g.Entities, e.Object()) })
		if i >= 0 {
			g := ProfileList[i]
			if g.Removed {
				continue
			}
			setDisabled(e, g.hidden(c))
		}
		out = append(out, e)
	}
	return out
}

// setDisabled sets DisabledByDefault of an entity's Base.
func setDisabled(e esphome.Entity, on bool) {
	v := reflect.ValueOf(e)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return
	}
	if f := v.Elem().FieldByName("DisabledByDefault"); f.IsValid() && f.CanSet() {
		f.SetBool(on)
	}
}

// Shipped is whether this build carries the component or the entity of that name.
func Shipped(name string) bool {
	return !slices.ContainsFunc(ProfileList, func(g ProfileGroup) bool {
		return g.Removed && (slices.Contains(g.Components, name) || slices.Contains(g.Entities, name))
	})
}

// showAll is the "Show all settings" switch.
type showAll struct{ sw *esphome.Switch }

var showAllSetting = &showAll{sw: &esphome.Switch{Base: esphome.Base{
	ObjectID: "show_all_settings", Name: "Show all settings", Icon: "mdi:eye",
	Category: esphome.CategoryConfig,
}}}

func init() {
	showAllSetting.sw.OnCommand = func(on bool) { _ = SetShowAll(on) }
	Register(Device, showAllSetting)
}

// SetShowAll turns "Show all settings" on or off, and has Home Assistant read the entities again.
func SetShowAll(on bool) error {
	if err := config.Set().Profile().ShowAll(on); err != nil {
		slog.Warn("saving a setting failed", "setting", "show_all_settings", "err", err)
		showAllSetting.sw.Set(config.Get().Profile.ShowAll)
		return err
	}
	showAllSetting.sw.Set(on)
	slog.Info("setting changed", "setting", "show_all_settings", "on", on)
	ProfileChanged.Emit(struct{}{})
	Relist.Emit(struct{}{})
	Reconnect.Emit(struct{}{})
	return nil
}

func (s *showAll) Name() string { return "show all settings" }

func (s *showAll) Entities() []esphome.Entity { return []esphome.Entity{s.sw} }

// Restore puts the switch where the device was left. What this edition does not carry is not started,
// and its saved settings are left as they were, so they hold again on a build that carries it.
func (s *showAll) Restore(c config.Config) { s.sw.Set(c.Profile.ShowAll) }
