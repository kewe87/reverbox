//go:build reverbox && !dot && !panel

package display

import (
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Who shows the home screen and what comes up on it, in the Reverbox edition: one choice, Home view, on
// the screen's settings and in Home Assistant.
//
//   - Browser: the home screen is an add-on's (panel.home), and it shows the voice turn, timers, alarms,
//     notifications, announcements, the doorbell and the night itself (panelkeep1). Nothing it claimed is
//     looked at first: each time there is something it is told (panel.keep), and where it does not answer
//     in time, or is not there, the device draws it as ever. Sounds are the device's either way.
//   - Standard: the device draws everything, and no add-on is offered the screen.
//
// A dark screen is lit for what the browser view is to show, and goes dark again after it.

func init() { component.Register(component.Device, homeViewSetting(), component.Order(61)) }

// The choices as Home Assistant names them. With no browser view installed there is only the last.
const (
	homeViewStandardLabel = "Standard"
	homeViewBrowserLabel  = "Browser"
	homeViewNoneLabel     = "Standard (no browser view installed)"
)

type homeViewSelect struct {
	sel  *esphome.Select
	opts *component.Options
}

var homeViewSetting = sync.OnceValue(func() *homeViewSelect {
	h := &homeViewSelect{sel: &esphome.Select{
		Base: esphome.Base{ObjectID: "home_view", Name: "Home view", Icon: "mdi:monitor-dashboard",
			Category: esphome.CategoryConfig},
		Options: []string{homeViewNoneLabel},
	}}
	h.opts = component.NewOptions(h.sel)
	h.sel.OnCommand = func(v string) {
		switch v {
		case homeViewStandardLabel:
			h.choose(config.HomeViewStandard)
		case homeViewBrowserLabel:
			h.choose(config.HomeViewBrowser)
		default:
			h.show()
		}
	}
	return h
})

func (h *homeViewSelect) Name() string { return "home view" }

func (h *homeViewSelect) Entities() []esphome.Entity {
	if !addons.Here {
		return nil
	}
	return []esphome.Entity{h.sel}
}

func (h *homeViewSelect) Restore(config.Config) {
	homeViewSettle()
	h.show()
}

// show puts on the select what is in force now.
func (h *homeViewSelect) show() {
	options, now := []string{homeViewNoneLabel}, homeViewNoneLabel
	if homeViewAddon() != "" {
		options, now = []string{homeViewStandardLabel, homeViewBrowserLabel}, homeViewStandardLabel
		if v, _ := homeViewWanted(config.Get()); v == config.HomeViewBrowser {
			now = homeViewBrowserLabel
		}
	}
	if h.opts.Set(options) {
		turnReconnect() // Home Assistant reads a select's options only as it connects
	}
	h.sel.Set(now)
}

// choose is the choice made, on the screen or in Home Assistant.
func (h *homeViewSelect) choose(v string) {
	if err := config.Set().Screen().HomeView(v); err != nil {
		slog.Error("saving a setting failed", "setting", "home_view", "err", err)
	}
	slog.Info("setting changed", "setting", "home_view", "value", v)
	h.show()
	// The display's own wake, as the add-on faces have it: Get from here would be an initialization cycle.
	addonFace.mu.Lock()
	wake := addonFace.wake
	addonFace.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// homeViewSettingRow is the Display card's row for Home view. A tap changes it.
func homeViewSettingRow() settingRow {
	row := settingRow{id: homeViewRow, label: tr("reverbox_home_view"), sub: tr("reverbox_home_view_sub"),
		kind: ctlChoice, value: tr("reverbox_standard")}
	if homeViewAddon() == "" {
		row.sub = tr("reverbox_home_view_none")
	} else if v, _ := homeViewWanted(config.Get()); v == config.HomeViewBrowser {
		row.value = tr("reverbox_browser")
	}
	return row
}

func homeViewRows() []settingRow { return []settingRow{homeViewSettingRow()} }

// homeViewTap takes a tap on that row.
func homeViewTap() {
	if homeViewAddon() == "" {
		return // the row says why
	}
	v := config.HomeViewBrowser
	if now, _ := homeViewWanted(config.Get()); now == config.HomeViewBrowser {
		v = config.HomeViewStandard
	}
	homeViewSetting().choose(v)
}

// homeViewRefresh follows the installed add-ons changing.
func homeViewRefresh() {
	homeViewSettle()
	homeViewSetting().show()
}

// homeViewWanted is the choice c holds, and whether that is settled. A device set up before there was one
// goes by what it had: a style the device draws stays the device's, and anything else is the browser.
// Which of the two an add-on's style is, is known once the add-ons are loaded.
func homeViewWanted(c config.Config) (string, bool) {
	if v := c.Screen.HomeView; v != "" {
		return v, true
	}
	if c.Screen.ClockStyle == styleClassic {
		return config.HomeViewBrowser, true
	}
	id, addon := addonFaceID(c.Screen.ClockStyle)
	if !addon {
		return config.HomeViewStandard, true
	}
	if t := addonFacesNow.Load(); t != nil {
		if panel, known := t.panels[id]; known {
			if panel {
				return config.HomeViewBrowser, true
			}
			return config.HomeViewStandard, true
		}
	}
	return config.HomeViewBrowser, false
}

// homeViewSettle writes down the choice of a device set up before there was one, so that choosing a clock
// style afterwards does not change it.
func homeViewSettle() {
	c := config.Get()
	if c.Screen.HomeView != "" {
		return
	}
	if v, sure := homeViewWanted(c); sure {
		if err := config.Set().Screen().HomeView(v); err != nil {
			slog.Error("saving a setting failed", "setting", "home_view", "err", err)
		}
	}
}

// homeViewAddon is the add-on that is the browser view: the one Clock style last named, else the first of
// the installed ones that run their own display; "" for none.
func homeViewAddon() string {
	if id, ok := panelHomeOf(config.Get().Screen.ClockStyle); ok {
		return id
	}
	t := addonFacesNow.Load()
	if t == nil {
		return ""
	}
	var ids []string
	for id, panel := range t.panels {
		if panel {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return slices.Min(ids)
}

// panelHomeChosen is the add-on that has the home screen now, or "".
func panelHomeChosen() string {
	if v, _ := homeViewWanted(config.Get()); v != config.HomeViewBrowser {
		return ""
	}
	return homeViewAddon()
}

// clockStylesOffered is what Clock style offers of list: the faces the device draws. Who shows the home
// screen is Home view's alone to say.
func clockStylesOffered(list []clockStyleChoice) []clockStyleChoice { return drawnStyles(list) }

// panelAsker is the part of the add-on host this edition needs beside panelKeeper.
type panelAsker interface {
	PanelKeeps(id string) bool
	OfferPanelFor(id string, untouched bool) bool
}

// Asked for by a type assertion, which fails without a word (panelKeeper).
var _ panelAsker = (*addonhost.Host)(nil)

// panelClaims is what the browser view id is asked to show: all of it. Nothing for a view that cannot be
// asked (no panel.keep).
func (d *Display) panelClaims(id string) []string {
	h, ok := addonHost().(panelAsker)
	if !ok || id == "" || !h.PanelKeeps(id) {
		return nil
	}
	return addonapi.Keeps
}

// homeViewHasScreen is whether the browser view has the screen. The device then opens no page of its own
// after a question or for its assistant: the view shows what it shows. A view that does not answer has
// lost the screen (panel.keep), so the pages open as ever. One that is waited for counts as having it. Safe
// under d.mu.
func (d *Display) homeViewHasScreen() bool {
	chosen := panelHomeChosen()
	if chosen == "" {
		return false
	}
	d.addon.panel.mu.Lock()
	defer d.addon.panel.mu.Unlock()
	return d.addon.panel.owner == chosen || d.addon.panel.home.awaited.Load()
}

// homeViewState is what the frame loop remembers for the browser view; it alone reads and writes it.
type homeViewState struct {
	back   atomic.Bool         // a person wants the view back without a wait: it is offered at the next free moment
	woke   *homeViewWoke       // the screen was lit for the view: how it was dark before
	seen   []addonapi.KeptItem // what was up in the last frame and has had its chance to light the screen
	gaveUp bool                // the view did not answer for what is up: it is not brought up for that again

	awaited atomic.Bool // an empty page is up, waiting for the view (homeview_dark_reverbox.go)
}

type homeViewWoke struct {
	at          time.Time
	room, night bool // out for the room or a sensor (awayDark), and for the night (nightDark)
}

// panelKeepOccasions is what is up now that the browser view id is to show, the night aside.
func (d *Display) panelKeepOccasions(now time.Time, id, phase string) []addonapi.KeptItem {
	if id == "" {
		return nil
	}
	return slices.DeleteFunc(d.panelKeepShow(now, phase, d.panelClaims(id)),
		func(it addonapi.KeptItem) bool { return it.What == addonapi.KeepNight })
}

// panelKeepFrame lights a dark screen for what the browser view is to show, at the start of a frame, and
// puts it dark again once that is over.
func (d *Display) panelKeepFrame(now time.Time, phase string) {
	d.panelHomeFrame()
	due := d.panelKeepOccasions(now, panelHomeChosen(), phase)
	if len(due) == 0 {
		d.addon.panel.home.seen, d.addon.panel.home.gaveUp = nil, false
		d.panelKeepDark(now)
		return
	}
	d.panelKeepWake(now, due)
}

// panelKeepWake lights the screen for due, once for each thing: a screen somebody turns off while it is
// still up stays off. A notice or an announcement waits out the night in the dark, as on the device's own
// pages.
func (d *Display) panelKeepWake(now time.Time, due []addonapi.KeptItem) {
	if coverClosed() {
		return
	}
	night := nightNow(now)
	if night {
		due = slices.DeleteFunc(due, func(it addonapi.KeptItem) bool {
			return it.What == addonapi.KeepNotify || it.What == addonapi.KeepAnnounce
		})
	}
	s := &d.addon.panel.home
	fresh := slices.ContainsFunc(due, func(it addonapi.KeptItem) bool { return !slices.Contains(s.seen, it) })
	s.seen = due
	d.mu.Lock()
	on, nightDark := d.on, d.nightDark
	d.mu.Unlock()
	if on || !fresh {
		return
	}
	if s.woke == nil {
		awayDark.mu.Lock()
		s.woke = &homeViewWoke{room: awayDark.dark, night: nightDark}
		awayDark.mu.Unlock()
	}
	s.woke.at = now
	slog.Info("screen: lit for the home view", "what", keptWhats(due))
	d.lightFromRoom(night)
}

// keptWhats is what each of items is.
func keptWhats(items []addonapi.KeptItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.What)
	}
	return out
}

// panelKeepDark puts a screen lit for the browser view dark again, unless somebody has touched it since or
// something else has it up now.
func (d *Display) panelKeepDark(now time.Time) {
	w := d.addon.panel.home.woke
	if w == nil {
		return
	}
	d.addon.panel.home.woke = nil
	d.mu.Lock()
	on, touched := d.on, d.touchedAt
	d.mu.Unlock()
	if !on || touched.After(w.at) || d.panelHomeWanted(now) {
		return
	}
	d.mu.Lock()
	d.nightDark, d.nightGlow = w.night && nightNow(now), false
	d.mu.Unlock()
	slog.Info("screen: dark again after the home view")
	d.apply(false, d.ceilingOrDefault(), false)
	awayDark.mu.Lock()
	awayDark.dark = w.room
	awayDark.mu.Unlock()
	if w.room && presence.Override() == presence.Nothing {
		saveRoomDark(true)
	}
}

// panelKeepLit is whether the screen is lit for the browser view's sake: the night does not put it out.
func (d *Display) panelKeepLit() bool { return d.addon.panel.home.woke != nil }

// panelKeepDue is what the browser view is to be brought up for where it does not have the screen: nothing
// once it has failed to answer for what is up.
func (d *Display) panelKeepDue(now time.Time, phase string) []string {
	if d.addon.panel.home.gaveUp {
		return nil
	}
	return keptWhats(d.panelKeepOccasions(now, panelHomeChosen(), phase))
}

// panelKeepOffer offers the panel to the browser view for something that is up, on a dark screen and at
// the start of a voice turn too.
func (d *Display) panelKeepOffer(now time.Time) {
	chosen := panelHomeChosen()
	h, ok := addonHost().(panelAsker)
	if !ok || chosen == "" {
		return
	}
	phase, _ := d.panelBusyNow(now)
	if len(d.panelKeepDue(now, phase)) == 0 || d.panelHomeRefused(now) != "" {
		return
	}
	d.addon.homeFree = true // the offer is not taken back as this frame ends
	if h.OfferPanelFor(chosen, d.panelHomeUntouched(now)) {
		slog.Info("display: offered the panel to the home view", "addon", chosen)
	}
}

// panelKeepUp has a view that was stopped with the dark screen draw again before it is asked something.
func (d *Display) panelKeepUp(owner string) {
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	if on {
		d.panelHomeDark(owner)
	}
}

// panelKeepAnswered notes a view that did not answer for something that is up.
func (d *Display) panelKeepAnswered(something, answering bool) {
	if something && !answering {
		d.addon.panel.home.gaveUp = true
	}
}

// panelKeepNightReason is kept with the night in it where the view shows something: the night does not take
// the screen from a view that is showing a ring.
func (d *Display) panelKeepNightReason(kept []string) []string {
	if panelKeepBusy(kept) {
		return append(slices.Clone(kept), addonapi.KeepNight)
	}
	return kept
}

// panelHomeSoon is how long after the last touch the browser view is back where only the clock is up, with
// no return time of the owner's own: less than 15 seconds, the frame that offers it included.
const panelHomeSoon = 15*time.Second - panelHomeLook

// panelHomeUntouched is whether a browser view a person put away may be offered again: at once after they
// asked for it back, else once the screen has been left alone for the return time.
func (d *Display) panelHomeUntouched(now time.Time) bool {
	if d.addon.panel.home.back.Load() {
		return true
	}
	d.mu.Lock()
	touched := d.touchedAt
	d.mu.Unlock()
	wait := panelHomeSoon
	if set := config.Get().Dashboard.ReturnAfter; set > 0 {
		wait = time.Duration(set) * time.Second
	}
	return now.Sub(touched) >= wait
}

// panelSwipeOut ends owner's panel for a swipe down from the top edge. From the browser view that one
// swipe opens the settings, and the view is back once they and what they open are closed. The settings
// are the device's own drawing, so they are the way out of a view that hangs.
func (d *Display) panelSwipeOut(h screenHost, owner string) {
	home := h.PanelHome() == owner
	if h.ReleasePanel(owner, addonapi.PanelReasonGesture) == "" {
		return
	}
	panelExitChime()
	if home {
		d.panelHomeSheet()
		d.addon.panel.home.back.Store(true)
	}
}

// homeViewAsked is the add-on a person last asked to come up, until a frame has looked at it.
var homeViewAsked atomic.Pointer[string]

func init() {
	addonhost.HomeViewAsked.Listen(func(id string) { homeViewAsked.Store(&id) })
}

// panelHomeFrame takes up, at the start of a frame, that the browser view was asked for, and forgets the
// wish once the view has the screen. It lights nothing.
func (d *Display) panelHomeFrame() {
	chosen := panelHomeChosen()
	if asked := homeViewAsked.Swap(nil); asked != nil && chosen != "" && *asked == chosen {
		d.addon.panel.home.back.Store(true)
		if d.sheetUp() {
			d.closeSheet()
		}
	}
	d.addon.panel.mu.Lock()
	defer d.addon.panel.mu.Unlock()
	if chosen == "" || d.addon.panel.owner == chosen {
		d.addon.panel.home.back.Store(false)
		d.addon.panel.home.awaited.Store(false)
	}
}
