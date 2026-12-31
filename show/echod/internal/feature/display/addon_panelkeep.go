//go:build !dot

package display

import (
	"log/slog"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/doorbell"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view keeping the screen (panelkeep1, pkg/addonapi/panelkeep.go). Each frame the view has the
// panel, what is up that it is to show is put to it; while it answers, those are left out of what takes the
// panel back, and everything else takes it as ever. Who decides what it is to show is the edition's:
// addon_panelkeep_switch.go, and homeview_reverbox.go for the Reverbox edition.

// panelKeeper is the part of the add-on host this needs beside screenHost.
type panelKeeper interface {
	PanelClaims(id string) []string
	PanelKeep(id string, show []addonapi.KeptItem) bool
}

// The host is asked for these by a type assertion, which fails without a word: a host without them would
// never ask the view and take the screen back at every turn.
var _ panelKeeper = (*addonhost.Host)(nil)

// What the device reads of its own for what a view may show; variables so that a test can set them.
var (
	panelAnnouncement = func() (announce.Message, bool) { return announce.Get().Showing() }
	panelCameraView   = func() (home.CameraView, bool) { return home.Get().Camera() }
	// panelDoorCamera is the doorbell's camera for as long as a press of it is on the screen.
	panelDoorCamera = func(now time.Time) (string, bool) {
		st := doorbell.Get().Status()
		if st.Camera == "" {
			return "", false
		}
		if panelDoorbellUp(now) {
			return st.Camera, true
		}
		// Its view is up a minute from the first frame, a little past the minute from the press.
		v, up := panelCameraView()
		return st.Camera, up && now.Sub(st.LastPress) < 2*time.Minute && isDoorView(v, st.Camera)
	}
)

func isDoorView(v home.CameraView, camera string) bool { return v.Entity == camera && v.Addon == "" }

// panelKeepsNotice is whether a notification can be an add-on's to show: one with buttons is a question
// asked at the device, a critical one rings until answered there, and the device's own notes are its own.
func panelKeepsNotice(n notify.Notification) bool {
	return !n.Own && !n.Critical && len(n.Buttons) == 0
}

// panelDoorKept is whether the camera view v is the doorbell's, and the home view's to show.
func panelDoorKept(kept []string, now time.Time, v home.CameraView) bool {
	if !slices.Contains(kept, addonapi.KeepDoorbell) {
		return false
	}
	camera, up := panelDoorCamera(now)
	return up && isDoorView(v, camera)
}

// keptOut is the voice phase and whether the board is busy without what the home view shows (kept).
func (d *Display) keptOut(now time.Time, phase string, board bool, kept []string) (string, bool) {
	if slices.Contains(kept, addonapi.KeepVoice) {
		phase = ""
	}
	if slices.Contains(kept, addonapi.KeepTimer) || slices.Contains(kept, addonapi.KeepAlarm) {
		board = d.panelKeepBoard(now)
	}
	return phase, board
}

// panelKeep puts to the home view owner what is up that it shows itself, for a frame it has the panel
// in. It answers the voice phase and whether the board is busy without what the view shows, and what
// that is.
func (d *Display) panelKeep(isHome bool, now time.Time, owner, phase string, board bool) (string, bool, []string) {
	h, ok := addonHost().(panelKeeper)
	if !isHome || !ok {
		return phase, board, nil
	}
	claims := d.panelClaims(owner)
	show := d.panelKeepShow(now, phase, claims)
	if len(show) > 0 {
		d.panelKeepUp(owner)
	}
	answering := h.PanelKeep(owner, show)
	d.panelKeepAnswered(len(show) > 0, answering)
	if !answering {
		show = nil
	}
	var kept []string
	for _, it := range show {
		kept = append(kept, it.What)
	}
	d.panelKeepNight(now, slices.Contains(kept, addonapi.KeepNight))
	phase, board = d.keptOut(now, phase, board, kept)
	return phase, board, kept
}

// panelKeepShow is everything up now that claims lets the view show.
func (d *Display) panelKeepShow(now time.Time, phase string, claims []string) []addonapi.KeptItem {
	var show []addonapi.KeptItem
	claimed := func(what string) bool { return slices.Contains(claims, what) }
	add := func(it addonapi.KeptItem) {
		if claimed(it.What) {
			show = append(show, it)
		}
	}
	if phase != "" && phase != "idle" {
		add(addonapi.KeptItem{What: addonapi.KeepVoice})
	}
	// Rings go together: with one that is not the view's to show, the device draws the ringing page.
	timer, alarm, preview := d.panelKeepRings(now)
	if !preview && (timer == "" || claimed(addonapi.KeepTimer)) && (alarm == nil || claimed(addonapi.KeepAlarm)) {
		if timer != "" {
			add(addonapi.KeptItem{What: addonapi.KeepTimer, Label: timer})
		}
		if alarm != nil {
			add(addonapi.KeptItem{What: addonapi.KeepAlarm, Label: alarm.Label})
		}
	}
	if n, up := panelNotifyCard(); up && panelKeepsNotice(n) {
		add(addonapi.KeptItem{What: addonapi.KeepNotify, Title: n.Title, Message: n.Message, Icon: n.Icon})
	}
	if m, up := panelAnnouncement(); up {
		add(addonapi.KeptItem{What: addonapi.KeepAnnounce, From: m.From, Message: m.Text})
	}
	if camera, up := panelDoorCamera(now); up {
		add(addonapi.KeptItem{What: addonapi.KeepDoorbell, Camera: camera})
	}
	if claimed(addonapi.KeepNight) && d.panelNightDue(now) {
		add(addonapi.KeptItem{What: addonapi.KeepNight})
	}
	return show
}

// panelNightShows is whether it is night and the night shows something: a screen the owner has dark at
// night is the device's to put out.
func panelNightShows(now time.Time) bool { return panelKeepNightLit() && nightNow(now) }

// panelNightDue is whether a home view is to show the night now: once the screen has been left alone as
// long as the night waits, and then until somebody touches it. A voice turn lifts no night light.
func (d *Display) panelNightDue(now time.Time) bool {
	if !panelNightShows(now) || panelStreamActive() {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return now.Sub(d.touchedAt) >= nightIdle && (d.nightGlow || now.Sub(d.viewAt) >= nightIdle)
}

// panelKeepNight puts the backlight down to the night light's level under a view that shows the night,
// and back up once somebody touches it or the night is over.
func (d *Display) panelKeepNight(now time.Time, shown bool) {
	night := panelNightShows(now)
	d.mu.Lock()
	glow := d.nightGlow
	switch {
	case shown:
		d.nightGlow = true
	case !night || now.Sub(d.touchedAt) < nightIdle:
		d.nightGlow = false
	}
	changed := glow != d.nightGlow
	d.mu.Unlock()
	d.showNightMode(nightNow(now))
	if changed {
		slog.Info("screen: home view, night light", "on", !glow)
		d.relight(true)
	}
}

// panelKeepNightOffer is whether the chosen home view shows the night itself, so it is offered the panel
// at night too.
func (d *Display) panelKeepNightOffer(now time.Time) bool {
	return panelNightShows(now) && slices.Contains(d.panelClaims(panelHomeChosen()), addonapi.KeepNight)
}

// panelKeepBusy is whether the view shows something the screen must not dim or go out under.
func panelKeepBusy(kept []string) bool {
	return slices.ContainsFunc(kept, func(k string) bool { return k != addonapi.KeepNight })
}
