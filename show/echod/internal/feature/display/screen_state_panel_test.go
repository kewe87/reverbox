//go:build panel

package display

import (
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/camstream"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelscreen/panelfake"
)

// What only informs leaves the screen "home"; what wants somebody at the device does not.
func TestOnlyWhatNeedsSomebodyTakesTheScreen(t *testing.T) {
	clock := func() scene {
		return scene{now: time.Date(2026, 12, 11, 14, 7, 0, 0, time.Local), phase: "idle"}
	}
	if s := clock(); needsDevice(&s) {
		t.Fatal("the plain clock needs somebody")
	}

	stays := map[string]func(*scene){
		"a mute mark":                func(s *scene) { s.muted = true },
		"a lost link":                func(s *scene) { s.linkDown = "Wi-Fi" },
		"the next alarm":             func(s *scene) { s.alarms.Next = &alarm.Upcoming{} },
		"a running timer":            func(s *scene) { s.timers = []timer.Countdown{{}} },
		"a snoozed alarm":            func(s *scene) { s.alarms.Snoozed = []alarm.Upcoming{{}} },
		"a missed ring":              func(s *scene) { s.missed = "Missed alarm at 7:00" },
		"the music page":             func(s *scene) { s.nowPlaying = true },
		"the music strip":            func(s *scene) { s.strip = true },
		"the night light":            func(s *scene) { s.nightDim = true },
		"the night clock":            func(s *scene) { s.redClock = true },
		"the screensaver":            func(s *scene) { s.slideshowScreensaver = image.NewRGBA(image.Rect(0, 0, 1, 1)) },
		"an add-on's home face":      func(s *scene) { s.addonFace = &addonFaceView{} },
		"an add-on's card":           func(s *scene) { s.addonCard = &addonCardView{} },
		"the camera watched":         func(s *scene) { s.streaming = true },
		"the room listened to":       func(s *scene) { s.listening = true },
		"an add-on hearing the room": func(s *scene) { s.addonListening = true },
	}
	for name, set := range stays {
		s := clock()
		set(&s)
		if needsDevice(&s) {
			t.Errorf("%s: takes the screen from the app's page", name)
		}
	}

	takes := map[string]func(*scene){
		"a ringing alarm":            func(s *scene) { s.ring.alarm = &alarm.Ring{} },
		"a ringing timer":            func(s *scene) { s.ring.timer = "eggs" },
		"an alarm in the alarm view": func(s *scene) { s.alarms.Ringing = &alarm.Ring{} },
		"the light before an alarm":  func(s *scene) { s.sunrise = 0.5 },
		"a turn":                     func(s *scene) { s.phase = "listening" },
		"an answer lingering":        func(s *scene) { s.phase = "lingering" },
		"a turn over the page":       func(s *scene) { s.cue = "listening" },
		"a turn's bars":              func(s *scene) { s.eq = &eqView{} },
		"a turn over an add-on":      func(s *scene) { s.turnOver = true },
		"longer listening":           func(s *scene) { s.longer = longerView{addon: "notes"} },
		"a call":                     func(s *scene) { s.call.Phase = phone.Ringing },
		"a video":                    func(s *scene) { s.showVideo = true },
		"a video asking":             func(s *scene) { s.showVideoAsk = true },
		"a camera view":              func(s *scene) { s.showCamera = true },
		"a cast":                     func(s *scene) { s.showCast = true },
		"a cast asking":              func(s *scene) { s.showCastAsk = true },
		"the Wi-Fi pages":            func(s *scene) { s.showWifi = true },
		"the hotspot and its notice": func(s *scene) { s.portal = &portalView{} },
		"the QR scan":                func(s *scene) { s.qrscan = &qrScanView{} },
		"the camera test":            func(s *scene) { s.camtest = &camTestView{} },
		"Bluetooth pairing":          func(s *scene) { s.bt.Pairing = true },
		"the setup page asking":      func(s *scene) { s.setupAsking = true },
		"the PIN pad":                func(s *scene) { s.pin.open = true },
		"an update":                  func(s *scene) { s.updateActive = true },
		"a pop-up":                   func(s *scene) { s.popup = &hass.Event{} },
		"a notification":             func(s *scene) { s.showNotification = true },
		"a reminder":                 func(s *scene) { s.showReminder = true },
		"an announcement":            func(s *scene) { s.showAnnouncement = true },
		"an announcement recording":  func(s *scene) { s.announceRecording = true },
		"the photo's sheet":          func(s *scene) { s.photoHide = &photoHideView{} },
		"the settings":               func(s *scene) { s.showSheet = true },
		"the drawer":                 func(s *scene) { s.showDrawer = true },
		"the apps list":              func(s *scene) { s.appsPop = true },
		"the volume":                 func(s *scene) { s.showVolume = true },
		"the volume slider":          func(s *scene) { s.volSlider.open = true },
		"the forecast":               func(s *scene) { s.showWeather = true },
		"the rain map":               func(s *scene) { s.showRadar = true },
		"the calendar":               func(s *scene) { s.showCalendar = true },
		"a weather alert":            func(s *scene) { s.showAlert = true },
		"the dashboard":              func(s *scene) { s.showDash = true },
		"the deck":                   func(s *scene) { s.showDeck = true },
		"an add-on's page":           func(s *scene) { s.addonPage = &addonPageView{} },
	}
	for name, set := range takes {
		s := clock()
		set(&s)
		if !needsDevice(&s) {
			t.Errorf("%s: home, so a page of the app's would hide it", name)
		}
	}
}

// The whole frame says the screen's state on the control line, once at each change, and busy for the
// frames that end early (a dark panel).
func TestTheFrameSaysTheScreenState(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	panelfake.Start(t, 1280, 800)
	dev, err := screen.Open()
	if err != nil {
		t.Fatal(err)
	}
	d := portraitDisplay(t, dev)
	d.view.Phase = "idle" // as New leaves it

	var said []string
	var screenSaid, watchSaid string
	was := tellScreen
	tellScreen = func(line string) {
		said = append(said, line)
		if strings.HasPrefix(line, "watch ") {
			watchSaid = line
		} else {
			screenSaid = line
		}
	}
	screenState.mu.Lock()
	screenState.said, screenState.saidWatch = "", ""
	screenState.mu.Unlock()
	t.Cleanup(func() { tellScreen = was })

	step := func(what, want string, set func()) {
		t.Helper()
		set()
		d.frame()
		if screenSaid != want {
			t.Fatalf("%s: said %q, want %q last", what, said, want)
		}
	}
	step("the clock", "screen home", func() {})
	step("an alarm ringing", "screen busy", func() { d.ringPreview = time.Now().Add(time.Hour) })
	step("the alarm stopped", "screen home", func() { d.ringPreview = time.Time{} })
	step("listening", "screen busy", func() { d.view.Phase = "listening" })
	step("the turn over", "screen home", func() { d.view.Phase = "idle" })
	step("the Wi-Fi page", "screen busy", func() { d.wifiOpen = true })
	step("the Wi-Fi page closed", "screen home", func() { d.wifiOpen = false })
	step("the settings", "screen busy", func() { d.sheet, d.sheetAt = true, time.Now() })
	step("the settings closed", "screen home", func() { d.sheet = false })
	step("the screen off", "screen busy", func() { d.on = false })
	step("the screen on", "screen home", func() { d.on = true })

	before := slices.Clone(said)
	d.frame()
	if !slices.Equal(before, said) {
		t.Errorf("a frame with nothing changed said %q", said[len(before):])
	}

	if watchSaid != "watch none" {
		t.Fatalf("said %q with nobody watching", watchSaid)
	}
	// Somebody watching the camera, a recorder all day say: the page stays, and is told to mark it.
	release := camstream.PageWatching()
	t.Cleanup(func() {
		release()
		time.Sleep(3500 * time.Millisecond) // the mark lingers (camstream), and other tests draw frames
	})
	step("the camera watched", "screen home", func() {})
	if watchSaid != "watch camera" {
		t.Fatalf("said %q with the camera watched", watchSaid)
	}
}
