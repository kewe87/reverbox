//go:build panel

package display

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelscreen/panelfake"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// pageRig is a panel's display with what it says on the control line kept.
type pageRig struct {
	t *testing.T
	d *Display

	mu   sync.Mutex
	last map[string]string // first word -> the latest line
}

func newPageRig(t *testing.T) *pageRig {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	panelfake.Start(t, 1280, 800)
	dev, err := screen.Open()
	if err != nil {
		t.Fatal(err)
	}
	r := &pageRig{t: t, d: portraitDisplay(t, dev), last: map[string]string{}}
	r.d.view.Phase = "idle"
	keep := func(line string) {
		kind, _, _ := strings.Cut(line, " ")
		r.mu.Lock()
		defer r.mu.Unlock()
		r.last[kind] = line
	}
	was, once := tellScreen, tellOnce
	tellScreen, tellOnce = keep, keep
	screenState.mu.Lock()
	screenState.said, screenState.saidWatch, screenState.saidText = "", "", 0
	screenState.mu.Unlock()
	homeViewReset(false)
	if err := config.Set().Screen().HomeViewKeeps(true); err != nil {
		t.Fatal(err)
	}

	run, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = timer.Get().Run(run) }()
	t.Cleanup(func() {
		timer.Get().Stop()
		stop()
		<-done
		homeViewReset(false)
		tellScreen, tellOnce = was, once
	})
	return r
}

func (r *pageRig) said(kind string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last[kind]
}

func (r *pageRig) page(line string) { r.d.pageSays(strings.Fields(line)) }

// screen draws a frame and checks who has the screen after it.
func (r *pageRig) screen(what, want string) {
	r.t.Helper()
	r.d.frame()
	if got := r.said("screen"); got != "screen "+want {
		r.t.Fatalf("%s: said %q, want screen %s", what, got, want)
	}
}

// The app is told the text size its page is to draw at: 100 until one is chosen, and each new choice.
func TestTheAppIsToldTheTextSize(t *testing.T) {
	r := newPageRig(t)
	r.d.frame()
	if got := r.said("textsize"); got != "textsize 100" {
		t.Fatalf("said %q, want textsize 100", got)
	}
	if err := config.Set().Screen().TextSize(125); err != nil {
		t.Fatal(err)
	}
	r.d.frame()
	if got := r.said("textsize"); got != "textsize 125" {
		t.Fatalf("after choosing 125 %%, said %q", got)
	}
}

// asked is the latest panel.keep put to the page.
func (r *pageRig) asked() addonapi.PanelKeep {
	r.t.Helper()
	var k addonapi.PanelKeep
	if err := json.Unmarshal([]byte(strings.TrimPrefix(r.said("ev_keep"), "ev_keep ")), &k); err != nil {
		r.t.Fatalf("ev_keep %q: %v", r.said("ev_keep"), err)
	}
	return k
}

func (r *pageRig) ringTimer() {
	r.t.Helper()
	timer.Get().Start("pasta", 10*time.Millisecond)
	r.waitRinging(true)
}

func (r *pageRig) waitRinging(want bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, up := timer.Get().RingingName(); up == want {
			return
		}
		if time.Now().After(end) {
			r.t.Fatalf("ringing is not %v", want)
		}
	}
}

func seqLine(seq uint64) string {
	b, _ := json.Marshal(seq)
	return "kept " + string(b)
}

// A page that shows the ring keeps the screen while it answers, and can end it.
func TestThePageKeepsARingingTimer(t *testing.T) {
	r := newPageRig(t)
	r.page("on")
	r.page("keeps timer volume bogus")
	r.screen("idle", "home")
	if k := r.asked(); len(k.Show) != 0 {
		t.Fatalf("asked to show %v with nothing up", k.Show)
	}
	// The screen and the Wi-Fi as the add-on interface names them.
	if s := r.said("ev_state"); !strings.Contains(s, `"screen":"on"`) || !strings.Contains(s, `"wifi":{"connected":`) ||
		!strings.Contains(s, `"mic_muted":false`) {
		t.Errorf("state %q", s)
	}
	if r.said("ev_alarms") == "" || !strings.Contains(r.said("ev_host"), "ring.stop") {
		t.Errorf("alarms %q, host %q", r.said("ev_alarms"), r.said("ev_host"))
	}

	r.ringTimer()
	r.screen("a timer rings", "home")
	k := r.asked()
	if len(k.Show) != 1 || k.Show[0].What != addonapi.KeepTimer || k.Show[0].Label != "pasta" || k.WithinMs != 1000 {
		t.Fatalf("asked %+v", k)
	}
	r.page(seqLine(k.Seq))
	time.Sleep(addonapi.PanelKeepWithin + 100*time.Millisecond)
	r.screen("a second later, confirmed", "home")

	r.page("act 7 ring.stop")
	if got := r.said("ev_done"); got != "ev_done 7 ok" {
		t.Fatalf("ring.stop answered %q", got)
	}
	r.waitRinging(false)
	r.screen("stopped from the page", "home")
	if k := r.asked(); len(k.Show) != 0 {
		t.Fatalf("still asked to show %v", k.Show)
	}

	for line, want := range map[string]string{
		"act 8 mic.unmute":      "ev_done 8 not something this device does",
		"act 9 volume.set 2":    "ev_done 9 level must be 0 to 1",
		"act 10 volume.set x":   "ev_done 10 level must be 0 to 1",
		"act 11 ring.stop":      "ev_done 11 nothing is ringing",
		"act 12 notify.dismiss": "ev_done 12 that notification is not up any more",
	} {
		r.page(line)
		if got := r.said("ev_done"); got != want {
			t.Errorf("%s: answered %q, want %q", line, got, want)
		}
	}
}

// A page that doesn't answer loses the screen within a second or two; the ring goes on and ends here.
func TestAHungPageLosesTheScreen(t *testing.T) {
	r := newPageRig(t)
	r.page("on")
	r.page("keeps timer alarm")
	r.screen("idle", "home")
	r.ringTimer()
	r.screen("asked", "home")
	time.Sleep(addonapi.PanelKeepWithin + 100*time.Millisecond)
	r.screen("no answer", "busy")
	if _, up := timer.Get().RingingName(); !up {
		t.Fatal("the ring stopped with the page")
	}
	r.page(seqLine(r.asked().Seq)) // too late for this one
	r.screen("a late answer", "busy")
	ring.End() // as a button does, and the words to the assistant
	r.waitRinging(false)
	r.screen("idle again", "home")
}

// What the page doesn't claim is drawn here, and so is everything with no page or no claim.
func TestWithoutAClaimTheRingIsDrawnHere(t *testing.T) {
	r := newPageRig(t)
	r.screen("no page", "home")
	r.ringTimer()
	r.screen("no page", "busy")
	r.page("on")
	r.screen("a page that keeps nothing", "busy")
	r.page("keeps volume voice")
	r.screen("a page that doesn't claim timers", "busy")
	r.page("keeps timer")
	r.screen("claimed while it rings", "home")
	r.page("off")
	r.screen("the page is gone", "busy")
}

// With Home view keeps the screen off the page is asked to show nothing, and ends nothing it wasn't
// asked to show; switched off under a ring, it is told to take its own back.
func TestTheOwnersSwitch(t *testing.T) {
	r := newPageRig(t)
	off := func(v bool) {
		t.Helper()
		if err := config.Set().Screen().HomeViewKeeps(v); err != nil {
			t.Fatal(err)
		}
	}
	off(false)
	r.page("on")
	r.page("keeps timer")
	r.screen("idle", "home")
	r.ringTimer()
	r.screen("switched off", "busy")
	if k := r.asked(); len(k.Show) != 0 {
		t.Fatalf("asked to show %v with the switch off", k.Show)
	}
	r.page("act 1 ring.stop")
	if got := r.said("ev_done"); got != "ev_done 1 something rings that the view was not asked to show" {
		t.Fatalf("ring.stop answered %q", got)
	}
	off(true)
	r.screen("switched on", "home")
	if k := r.asked(); len(k.Show) != 1 {
		t.Fatalf("asked %v", k.Show)
	}
	off(false)
	r.screen("switched off under a ring", "busy")
	if k := r.asked(); len(k.Show) != 0 {
		t.Fatalf("the page was left showing %v", k.Show)
	}
}

// A page that shows the night has the night light's level until a finger, its own or the line's "touched".
func TestTheNightUnderAPage(t *testing.T) {
	r := newPageRig(t)
	nightNowOn(t, true)
	if err := config.Set().Screen().AtNightDark(true, true, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nightNowOn(t, false) })
	glow := func() bool {
		r.d.mu.Lock()
		defer r.d.mu.Unlock()
		return r.d.nightGlow
	}
	r.page("on")
	r.page("keeps night")
	r.screen("night", "home")
	if k := r.asked(); len(k.Show) != 1 || k.Show[0].What != addonapi.KeepNight || !glow() {
		t.Fatalf("asked %v, night light %v", r.asked().Show, glow())
	}
	r.d.touchedElsewhere(time.Now())
	r.screen("touched", "home")
	if k := r.asked(); len(k.Show) != 0 || glow() {
		t.Fatalf("after a touch: asked %v, night light %v", k.Show, glow())
	}
}

// A page with the bridge stands in for the screens here that only inform; what needs the device stays.
func TestWhatAPageStandsInFor(t *testing.T) {
	now := time.Date(2026, 12, 11, 14, 7, 0, 0, time.Local)
	clock := func() scene { return scene{now: now, phase: "idle"} }
	needs := func(claims, kept []string, set func(*scene)) bool {
		s := clock()
		set(&s)
		rest := withoutKept(leftToThePage(s, claims), kept, now)
		return needsDevice(&rest)
	}
	all := append([]string{keepVolume}, addonapi.Keeps...)
	for name, set := range map[string]func(*scene){
		"the drawer":    func(s *scene) { s.showDrawer = true },
		"the settings":  func(s *scene) { s.showSheet = true },
		"the forecast":  func(s *scene) { s.showWeather = true },
		"the calendar":  func(s *scene) { s.showCalendar = true },
		"the dashboard": func(s *scene) { s.showDash = true },
	} {
		if needs(all, nil, set) {
			t.Errorf("%s: takes the screen from a page with the bridge", name)
		}
	}
	for name, set := range map[string]func(*scene){
		"the PIN pad":           func(s *scene) { s.pin.open = true },
		"the Wi-Fi pages":       func(s *scene) { s.showWifi = true },
		"the setup page asking": func(s *scene) { s.setupAsking = true },
		"an update":             func(s *scene) { s.updateActive = true },
		"a call":                func(s *scene) { s.call.Phase = 1 },
		"a video":               func(s *scene) { s.showVideo = true },
		"a camera view":         func(s *scene) { s.showCamera = true },
	} {
		if !needs(all, all, set) {
			t.Errorf("%s: left to the page", name)
		}
	}
	for what, set := range map[string]func(*scene){
		addonapi.KeepVoice:    func(s *scene) { s.phase, s.cue = "listening", "listening" },
		addonapi.KeepTimer:    func(s *scene) { s.ring.timer = "eggs" },
		addonapi.KeepNotify:   func(s *scene) { s.showNotification = true },
		addonapi.KeepAnnounce: func(s *scene) { s.showAnnouncement = true },
		keepVolume:            func(s *scene) { s.showVolume = true },
	} {
		if needs(all, []string{what}, set) {
			t.Errorf("%s: drawn here though the page shows it", what)
		}
		if !needs(all, nil, set) {
			t.Errorf("%s: left to the page, which isn't showing it", what)
		}
	}
}
