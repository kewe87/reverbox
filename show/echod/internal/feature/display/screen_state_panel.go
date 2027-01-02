//go:build panel

package display

import (
	"slices"
	"strconv"
	"sync"

	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/feature/video"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelctl"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The panel's app may put a page of its own over the picture drawn here, so it is told on the control
// line (panelctl) who has the screen: "screen home" while nothing here needs somebody at the device,
// "screen busy" while something does. It is also told whether the room is seen or heard right now
// ("watch none", "camera", "room" or "both"), which it marks over its page as the dots here would. A
// line goes at each change, and panelctl sends the latest again on every new connection. An app takes
// the screen as busy until it has been told otherwise, and an app from before these lines ignores them.
//
// "textsize 110" is Screen text size (text_size.go), which the app draws its page's text at.

var screenState struct {
	mu        sync.Mutex
	home      bool   // what the frame under way has found
	watch     string // who sees or hears the room, as last found
	said      string // the screen line last sent
	saidWatch string // and the watch line
	saidText  int    // and the text size
}

// tellScreen sends a line to the app; a variable for the tests.
var tellScreen = panelctl.Send

// screenStateFrame begins a frame as busy. The caller defers what it returns, which says what the
// frame found: one that ends before screenStateScene (a dark panel, first run, the splash, an add-on's
// panel) stays busy.
func (d *Display) screenStateFrame() func() {
	screenState.mu.Lock()
	screenState.home = false
	screenState.mu.Unlock()
	return func() {
		d.homeViewEvents() // a page with the bridge is told what changed (homeview_panel.go)
		screenState.mu.Lock()
		defer screenState.mu.Unlock()
		if v := textSize(); v != screenState.saidText {
			screenState.saidText = v
			tellScreen("textsize " + strconv.Itoa(v))
		}
		// The mark goes first, so that it is there when the page comes up.
		if w := screenState.watch; w != "" && w != screenState.saidWatch {
			screenState.saidWatch = w
			tellScreen("watch " + w)
		}
		line := "screen busy"
		if screenState.home {
			line = "screen home"
		}
		if line != screenState.said {
			screenState.said = line
			tellScreen(line)
		}
	}
}

// screenStateScene is the frame's scene, complete: whether anything in it needs somebody at the device
// that the app's page doesn't show itself (homeview_panel.go).
func (d *Display) screenStateScene(s *scene) {
	// A custom screen somebody opened, not the one that stands in for the clock.
	d.mu.Lock()
	opened := d.customs.up != "" && s.custom.name != ""
	d.mu.Unlock()
	answered := d.answerUp(s.now)
	claims := homeViewClaims()
	var show []addonapi.KeptItem
	if len(claims) > 0 {
		show = d.pageShow(s, s.now, claims)
	}
	kept, trusted := d.homeViewAsk(s.now, show)
	if trusted && slices.Contains(claims, addonapi.KeepNight) {
		// The night light under a page that shows the night, up again at a touch, as under a home view.
		d.panelKeepNight(s.now, slices.Contains(kept, addonapi.KeepNight))
	}
	rest := *s
	if trusted {
		rest, opened = leftToThePage(rest, claims), false
		answered = answered && !slices.Contains(claims, addonapi.KeepVoice)
	}
	rest = withoutKept(rest, kept, s.now)
	home := !needsDevice(&rest) && !opened && !answered && !asksAtDevice() && !d.panelOwned() &&
		!d.alarmUrgent() && !video.Get().State().Active()
	screenState.mu.Lock()
	screenState.home = home
	screenState.watch = watchWord(s.streaming, s.listening || s.addonListening)
	screenState.mu.Unlock()
}

// watchWord names who sees or hears the room.
func watchWord(camera, room bool) string {
	switch {
	case camera && room:
		return "both"
	case camera:
		return "camera"
	case room:
		return "room"
	}
	return "none"
}

// needsDevice is whether the scene holds something that wants an answer or an action at the device, or
// that somebody there asked to see. What only informs (running and snoozed timers and alarms, a missed
// one, music, the night light and night clock, photos, a home face, an add-on's card) does not.
func needsDevice(s *scene) bool {
	switch {
	// Something sounding, or an alarm beginning with its light.
	case s.ring.any(), s.alarms.Ringing != nil, s.sunrise > 0:
	// A turn with everything asked back, and its answer.
	case s.phase != "idle", s.cue != "", s.turnOver, s.eq != nil, s.longer.up():
	// A call, a video.
	case s.call.Phase != phone.Idle, s.showVideo, s.showVideoAsk, s.showCamera, s.showCast, s.showCastAsk:
	// Setting up and pairing.
	case s.showWifi, s.portal != nil, s.qrscan != nil, s.camtest != nil, s.bt.Pairing:
	// Dialogs, questions, notices and an announcement being recorded.
	case s.setupAsking, s.pin.open, s.updateActive, s.popup != nil, s.showNotification, s.showReminder,
		s.showAnnouncement, s.announceRecording, s.photoHide != nil:
	// What somebody opened or asked to see.
	case s.showSheet, s.showDrawer, s.appsPop, s.showVolume, s.volSlider.open, s.showWeather, s.showRadar,
		s.showCalendar, s.showAlert, s.showDash, s.showDeck, s.addonPage != nil:
	default:
		return false
	}
	return true
}
