//go:build reverbox && !dot && !spot && !panel

package display

import (
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Home view (homeview_reverbox.go): who shows the home screen and what comes up on it.

// say puts a voice turn at phase: the device's own view of it, which is what a take reads, and the
// add-on host's, which is what an offer reads.
func (r *keepRig) say(phase string) {
	r.d.mu.Lock()
	r.d.view = voice.State{Phase: phase}
	r.d.mu.Unlock()
	if phase == "" {
		phase = addonapi.VoiceIdle
	}
	r.srv.Voice(addonapi.VoiceEvent{State: phase})
}

// over takes down whatever a keepOccasions entry put up.
func (r *keepRig) over() {
	r.ringing = false
	*r.card = notify.Notification{}
	panelKeepRingsNow = func(*Display, time.Time) (string, *alarm.Ring, bool) { return "", nil, false }
	panelAnnouncement = func() (announce.Message, bool) { return announce.Message{}, false }
	panelDoorbellUp = func(time.Time) bool { return false }
	panelDoorCamera = func(time.Time) (string, bool) { return "", false }
	panelCameraView = func() (home.CameraView, bool) { return home.CameraView{}, false }
	r.say("idle")
}

func (r *keepRig) off() { r.d.apply(false, r.d.ceilingOrDefault(), false) }

// offered waits for the next offer of the panel and takes it, with its page there at once.
func (r *keepRig) offered() {
	r.t.Helper()
	r.starting()
	r.drawn()
}

// starting is offered by a view whose page is still loading.
func (r *keepRig) starting() {
	r.t.Helper()
	panels := r.c.WatchPanel()
	for end := time.After(5 * time.Second); ; {
		select {
		case ev := <-panels:
			if ev.Event != addonapi.EventPanelOffer {
				continue
			}
			if _, err := r.c.PanelTake(keepContext(r.t)); err != nil {
				r.t.Fatalf("panel.take: %v", err)
			}
			return
		case <-end:
			r.t.Fatal("no offer")
		}
	}
}

// noOffer fails if the panel is offered within a moment.
func (r *keepRig) noOffer() {
	r.t.Helper()
	panels := r.c.WatchPanel()
	for end := time.After(200 * time.Millisecond); ; {
		select {
		case ev := <-panels:
			if ev.Event == addonapi.EventPanelOffer {
				r.t.Fatal("offered the panel")
			}
		case <-end:
			return
		}
	}
}

// resetAway forgets what the screen was out for.
func resetAway(t *testing.T) {
	clear := func() {
		awayDark.mu.Lock()
		awayDark.dark, awayDark.wasOn, awayDark.litAt, awayDark.why, awayDark.since = false, false, time.Time{}, presence.Nothing, time.Time{}
		awayDark.mu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

// Browser: every occasion is put to the view, whatever it claimed, and it keeps the screen while it answers.
func TestBrowserViewIsAskedForEverything(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t)
			r.say(o.phase)
			o.up(r)
			if !r.frame(o.phase) {
				t.Fatal("the screen went back")
			}
			k := r.asked()
			if !slices.Equal(k.Show, []addonapi.KeptItem{o.item}) {
				t.Fatalf("asked to show %+v, want %+v", k.Show, o.item)
			}
			r.answer(k)
			r.advance(time.Hour)
			if !r.frame(o.phase) {
				t.Fatal("the screen went back after the answer")
			}
		})
	}
}

// Standard: the view loses the screen at once, is not offered it, and the device draws every occasion.
// Back on Browser it is offered it again, with no restart.
func TestStandardDrawsItAllAndBrowserComesBack(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t)
			homeViewSetting().sel.OnCommand(homeViewStandardLabel)
			r.d.panelHomeBegin()
			if r.srv.PanelOwner() != "" || panelHomeChosen() != "" {
				t.Fatal("the view still has the screen")
			}
			r.say(o.phase)
			o.up(r)
			for range 3 {
				r.d.panelHomeBegin()
				if r.frame(o.phase) {
					t.Fatal("not the device's to draw")
				}
				r.d.panelHomeOffer(time.Now(), true)
			}
			r.noOffer()
			r.over()
			homeViewSetting().sel.OnCommand(homeViewBrowserLabel)
			r.d.panelHomeBegin()
			r.d.panelHomeOffer(time.Now(), true)
			r.offered()
			r.say(o.phase)
			o.up(r)
			if !r.frame(o.phase) {
				t.Fatal("the screen went back")
			}
			if k := r.asked(); !slices.Equal(k.Show, []addonapi.KeptItem{o.item}) {
				t.Fatalf("asked to show %+v", k.Show)
			}
		})
	}
}

// A dark screen is lit for what the view shows, and is dark again once that is over.
func TestADarkScreenShowsItInTheBrowserAndGoesDarkAgain(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			resetAway(t)
			r := keepDisplay(t)
			r.off()
			r.say(o.phase)
			o.up(r)
			if !r.frame(o.phase) {
				t.Fatal("the screen went back")
			}
			if !r.d.lit() {
				t.Fatal("still dark")
			}
			k := r.asked()
			if !slices.Equal(k.Show, []addonapi.KeptItem{o.item}) {
				t.Fatalf("asked to show %+v", k.Show)
			}
			r.answer(k)
			r.frame(o.phase)
			if !r.d.lit() {
				t.Fatal("dark while it is up")
			}
			r.over()
			r.frame("idle")
			if r.d.lit() {
				t.Fatal("not dark again")
			}
		})
	}
}

// Somebody touching a screen lit for the view has it.
func TestATouchKeepsAScreenLitForTheView(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	r.off()
	r.say("listening")
	r.frame("listening")
	r.d.mu.Lock()
	r.d.touchedAt = time.Now().Add(time.Second)
	r.d.mu.Unlock()
	r.over()
	r.frame("idle")
	if !r.d.lit() {
		t.Fatal("put out under somebody's hand")
	}
}

// Each thing lights the screen once: turned off while it is up it stays off, and the next one lights it.
func TestAScreenTurnedOffUnderANoticeStaysOff(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	r.off()
	*r.card = notify.Notification{Title: "Washer", Message: "Done"}
	r.frame("idle")
	if !r.d.lit() {
		t.Fatal("not lit for the notice")
	}
	r.off()
	for range 3 {
		r.frame("idle")
		if r.d.lit() {
			t.Fatal("lit again for the same notice")
		}
	}
	*r.card = notify.Notification{Title: "Dryer", Message: "Done"}
	r.frame("idle")
	if !r.d.lit() {
		t.Fatal("not lit for the next one")
	}
}

// Asleep, a voice turn lights the screen for itself; after it the screen is dark for the sleep still, and
// lights when that ends.
func TestAsleepTheScreenIsDarkAgainAfterATurn(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	d := r.d
	asleep(t, true)
	d.frameAt(time.Now(), false, false, false)
	if d.lit() {
		t.Fatal("not out for the sleep")
	}
	r.say("listening")
	r.frame("listening")
	if !d.lit() {
		t.Fatal("dark under a turn")
	}
	r.answer(r.asked())
	r.frame("listening")
	r.over()
	r.frame("idle")
	if d.lit() {
		t.Fatal("not dark again")
	}
	asleep(t, false)
	d.frameAt(time.Now().Add(time.Minute), false, false, false)
	if !d.lit() {
		t.Fatal("not lit once awake")
	}
}

// At night a ring lights a dark screen and leaves it the night's again; a notice waits in the dark.
func TestTheNightAndTheBrowserView(t *testing.T) {
	for _, o := range keepOccasions {
		quiet := o.name == "a notification" || o.name == "an announcement"
		t.Run(o.name, func(t *testing.T) {
			resetAway(t)
			r := keepDisplay(t)
			nightNowOn(t, true)
			t.Cleanup(func() { nightNowOn(t, false) })
			r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
			r.off()
			r.d.mu.Lock()
			r.d.nightDark = true
			r.d.mu.Unlock()
			r.say(o.phase)
			o.up(r)
			r.frame(o.phase)
			if r.d.lit() == quiet {
				t.Fatalf("lit %v", r.d.lit())
			}
			if quiet {
				return
			}
			r.d.mu.Lock()
			r.d.touchedAt = time.Now().Add(-time.Hour) // the release above counted as a touch
			r.d.mu.Unlock()
			r.d.night(time.Now(), true, voice.State{Phase: "idle"})
			if !r.d.lit() {
				t.Fatal("the night put it out under it")
			}
			r.over()
			r.frame("idle")
			r.d.mu.Lock()
			dark := r.d.nightDark
			r.d.mu.Unlock()
			if r.d.lit() || !dark {
				t.Fatalf("after it: lit %v, the night's %v", r.d.lit(), dark)
			}
		})
	}
}

// A view that does not have the screen is brought up for what comes up, on a dark screen and at the start
// of a voice turn too.
func TestTheViewIsBroughtUpForAnOccasion(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, o := range keepOccasions {
			t.Run(o.name+map[bool]string{false: "", true: " in the dark"}[dark], func(t *testing.T) {
				resetAway(t)
				r := keepDisplay(t)
				r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
				if dark {
					r.off()
				}
				r.say(o.phase)
				o.up(r)
				r.d.panelHomeBegin()
				r.frame(o.phase)
				r.offered()
				if !r.frame(o.phase) {
					t.Fatal("the view does not have the screen")
				}
				if k := r.asked(); !slices.Equal(k.Show, []addonapi.KeptItem{o.item}) {
					t.Fatalf("asked to show %+v", k.Show)
				}
				if !r.d.lit() {
					t.Fatal("dark")
				}
			})
		}
	}
}

// A screen that stays dark under something is not handed to the view: turned off by hand under a notice.
func TestNoOfferForAScreenThatStaysDark(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	r.off()
	*r.card = notify.Notification{Title: "Washer", Message: "Done"}
	r.frame("idle")
	r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
	r.off()
	r.d.panelHomeBegin()
	r.frame("idle")
	r.noOffer()
}

// The night light is a lit screen for this: a ring over it brings the view up.
func TestTheViewIsBroughtUpOverTheNightLight(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	must(t, config.Set().Screen().AtNightDark(true, false, false))
	nightNowOn(t, true)
	t.Cleanup(func() { nightNowOn(t, false) })
	r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
	r.d.mu.Lock()
	r.d.nightGlow = true
	r.d.mu.Unlock()
	keepOccasions[1].up(r) // a timer
	r.d.panelHomeBegin()
	r.frame("idle")
	r.offered()
}

// A view brought up that does not answer leaves it to the device, is not brought up again for the same
// thing, and is not held a failure: it may still have been starting.
func TestAViewThatDoesNotAnswerLeavesItToTheDevice(t *testing.T) {
	resetAway(t)
	r := keepDisplay(t)
	r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
	for i := range 7 { // more than the failures that end the offers
		r.say("listening")
		r.d.panelHomeBegin()
		r.frame("listening")
		r.offered()
		if !r.frame("listening") {
			t.Fatalf("turn %d: the view does not have the screen", i)
		}
		r.asked()
		r.advance(addonapi.PanelKeepWithin + time.Millisecond)
		if r.frame("listening") || r.srv.PanelOwner() != "" {
			t.Fatalf("turn %d: kept without an answer", i)
		}
		for range 3 {
			r.d.panelHomeBegin()
			r.frame("listening")
		}
		r.noOffer()
		r.over()
		r.frame("idle")
		r.advance(time.Minute)
	}
}

// With no view installed the device draws, the setting says so and keeps what was chosen.
func TestNoBrowserViewInstalled(t *testing.T) {
	fh, _, _ := useFaceHost(t)
	fh.addons = []addonhost.FaceAddon{{ID: "clock", Name: "Clock"}}
	refreshAddonFaces()
	d := &Display{poke: make(chan struct{}, 1)}
	sel := homeViewSetting().sel
	row := homeViewSettingRow()
	if panelHomeChosen() != "" || sel.Get() != homeViewNoneLabel || !slices.Equal(component.OptionsOf(sel), []string{homeViewNoneLabel}) {
		t.Errorf("chosen %q, state %q, options %v", panelHomeChosen(), sel.Get(), component.OptionsOf(sel))
	}
	if row.value != tr("reverbox_standard") || row.sub != tr("reverbox_home_view_none") {
		t.Errorf("row %q, %q", row.value, row.sub)
	}
	was := config.Get().Screen.HomeView
	if !d.profileTap(homeViewRow) || config.Get().Screen.HomeView != was {
		t.Errorf("a tap changed it from %q to %q", was, config.Get().Screen.HomeView)
	}

	fh.addons = append(fh.addons, addonhost.FaceAddon{ID: "wall", Name: "Wall", Panel: true})
	refreshAddonFaces()
	if panelHomeChosen() != "wall" || sel.Get() != homeViewBrowserLabel ||
		!slices.Equal(component.OptionsOf(sel), []string{homeViewStandardLabel, homeViewBrowserLabel}) {
		t.Errorf("installed: chosen %q, state %q, options %v", panelHomeChosen(), sel.Get(), component.OptionsOf(sel))
	}
}

// The row on the screen and the entity in Home Assistant are one setting, and Clock style is not a second
// one for it.
func TestTheHomeViewRowAndEntity(t *testing.T) {
	d, _, _ := homeDisplay(t)
	sel := homeViewSetting().sel
	row := func() settingRow {
		for _, r := range categoryCard(sheetView{st: settings{cat: catDisplay}}).rows {
			if r.id == homeViewRow {
				return r
			}
		}
		t.Fatal("no row")
		return settingRow{}
	}
	for _, want := range []struct{ value, label, stored string }{
		{tr("reverbox_standard"), homeViewStandardLabel, config.HomeViewStandard},
		{tr("reverbox_browser"), homeViewBrowserLabel, config.HomeViewBrowser},
	} {
		if !d.profileTap(homeViewRow) {
			t.Fatal("the tap was not taken")
		}
		if got := config.Get().Screen.HomeView; got != want.stored || row().value != want.value || sel.Get() != want.label {
			t.Errorf("stored %q, row %q, entity %q; want %q", got, row().value, sel.Get(), want.stored)
		}
	}
	sel.OnCommand(homeViewStandardLabel)
	if config.Get().Screen.HomeView != config.HomeViewStandard || row().value != tr("reverbox_standard") {
		t.Error("Home Assistant's choice did not reach the screen's row")
	}
	if slices.Contains(clockStyleOptions(), "Wall (Add-on)") {
		t.Errorf("Clock style offers the view too: %v", clockStyleOptions())
	}
}

// The forecast, the rain map and the calendar, asked for by a question or by the device's assistant, do
// not open over a browser view that has the screen. With Standard, or a view that is gone or does not
// answer, they open as ever.
func TestNoPageOfTheDevicesOverTheBrowserView(t *testing.T) {
	pages := map[string]struct {
		ask  func(d *Display)
		open func(d *Display) bool
	}{
		"the forecast, after a question": {
			ask:  func(d *Display) { question(d, "what is the weather tomorrow") },
			open: func(d *Display) bool { return time.Now().Before(d.weatherUntil) && !d.radar },
		},
		"the rain map, for the assistant": {
			ask: func(d *Display) {
				d.showPage("radar")
				question(d, "show me that")
			},
			open: func(d *Display) bool { return time.Now().Before(d.weatherUntil) && d.radar },
		},
		"the calendar, for the assistant": {
			ask:  func(d *Display) { d.showPage("calendar") },
			open: func(d *Display) bool { return time.Now().Before(d.calUntil) },
		},
	}
	views := map[string]struct {
		set  func(r *keepRig)
		open bool
	}{
		"browser": {set: func(*keepRig) {}},
		"standard": {open: true, set: func(r *keepRig) {
			homeViewSetting().sel.OnCommand(homeViewStandardLabel)
			r.d.panelHomeBegin()
			r.frame("idle")
		}},
		"the view gone": {open: true, set: func(r *keepRig) {
			r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
		}},
		"a view that does not answer": {open: true, set: func(r *keepRig) {
			r.say("listening")
			r.frame("listening")
			r.asked()
			r.advance(addonapi.PanelKeepWithin + time.Millisecond)
			r.frame("listening")
			r.say("idle")
		}},
	}
	for view, v := range views {
		for name, p := range pages {
			t.Run(view+", "+name, func(t *testing.T) {
				r := keepDisplay(t)
				calendarShown(t) // after the rig, which starts the config afresh
				v.set(r)
				p.ask(r.d)
				r.d.mu.Lock()
				got := p.open(r.d)
				r.d.mu.Unlock()
				if got != v.open {
					t.Fatalf("open %v, want %v", got, v.open)
				}
				if !v.open && !r.frame("idle") {
					t.Error("the screen was taken from the view")
				}
			})
		}
	}
}

// A tap on the clock's weather is the finger's, and opens the forecast whoever has the screen.
func TestATapStillOpensTheForecast(t *testing.T) {
	r := keepDisplay(t)
	if r.d.standinWeather(standinWhyTap, false, func() {}) {
		t.Error("taken over")
	}
}

// question is a turn that was heard to say words and has been answered.
func question(d *Display, words string) {
	d.changed(voice.State{Phase: "thinking", Heard: words})
	d.changed(voice.State{Phase: "idle", Heard: words, Reply: "Done."})
}

// calendarShown gives the device a calendar to show.
func calendarShown(t *testing.T) {
	t.Helper()
	must(t, home.Get().SetCalendarSources([]string{"calendar.one"}))
	t.Cleanup(func() { _ = home.Get().SetCalendarSources(nil) })
	if !calendarsShown() {
		t.Fatal("no calendar")
	}
}

// A device set up before there was the choice keeps what it had.
func TestHomeViewOfADeviceSetUpBefore(t *testing.T) {
	for name, c := range map[string]struct{ style, want string }{
		"nothing chosen":                  {"", config.HomeViewBrowser},
		"a drawn style":                   {styleBig, config.HomeViewStandard},
		"the browser view on Clock style": {"addon:wall", config.HomeViewBrowser},
		"an add-on's face":                {"addon:clock", config.HomeViewStandard},
		"an add-on not loaded yet":        {"addon:later", ""},
	} {
		t.Run(name, func(t *testing.T) {
			homeDisplay(t)
			must(t, config.Set().Screen().HomeView(""))
			must(t, config.Set().Screen().ClockStyle(c.style))
			homeViewSettle()
			if got := config.Get().Screen.HomeView; got != c.want {
				t.Fatalf("settled as %q, want %q", got, c.want)
			}
			if c.want == "" {
				return
			}
			// A clock style chosen afterwards does not change it.
			must(t, config.Set().Screen().ClockStyle(styleFlip))
			homeViewSettle()
			if got := config.Get().Screen.HomeView; got != c.want {
				t.Errorf("a clock style changed it to %q", got)
			}
		})
	}
}
