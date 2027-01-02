//go:build panel

package display

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/media"
	"github.com/HuskerMinion/techo5/echod/internal/feature/mute"
	"github.com/HuskerMinion/techo5/echod/internal/feature/panelservice"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelctl"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The app's page as the interface (window.homeView, docs/addon-api.md "Keeping the screen" for the
// ideas it takes). The app says over the control line what its page shows itself; what of that is up is
// put to it as a panel.keep is to a home view, and while it answers in time the screen stays the page's.
// Without the answer, without a page or without the bridge, or with Home view keeps the screen off,
// this screen is drawn as ever.
//
// From the app: "homeview on|off", "homeview keeps <what>...", "homeview kept <seq>",
// "homeview levels on|off" and "homeview act <id> <name> [<value>]".
// To the app: "ev_host", "ev_keep", "ev_voice", "ev_level", "ev_state" and "ev_alarms", each with one
// JSON object, and "ev_done <id> ok" or "ev_done <id> <why not>" for an act.

// keepVolume is the volume's level as it moves, which a page may show besides what a home view may.
const keepVolume = "volume"

// homeViewActs is what a page may ask of this side.
var homeViewActs = []string{"ring.stop", "ring.snooze", "notify.dismiss", "voice.stop", "voice.start", "volume.set", "speaker.mute"}

const levelEvery = 100 * time.Millisecond

var homeView struct {
	mu        sync.Mutex
	on        bool     // the app's page has the bridge
	claims    []string // what it shows itself
	levels    bool     // it wants the voice levels
	levelling bool     // and they are being read
	phase     string   // the voice phase, as last said

	// What it was last asked to show, and whether it answered.
	show   []addonapi.KeptItem
	seq    uint64
	sent   time.Time
	waits  time.Time // since when an ask has been unanswered; zero for none
	failed bool      // it did not answer: not asked again until nothing is up
	fresh  bool      // a page to be told how things stand, nothing up included

	hostSaid, stateSaid string
	alarmsSaid          *addonapi.Alarms
}

// tellOnce sends a line that is not worth sending again; a variable for the tests.
var tellOnce = panelctl.Tell

func init() {
	panelctl.Handle("homeview", func(args []string) { Get().pageSays(args) })
	panelctl.OnConnect(func() { homeViewReset(false) }) // an app that connects says anew what it has
	voice.Changed.Listen(homeViewVoice)
}

func tellPage(kind string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	tellScreen("ev_" + kind + " " + string(b))
}

// homeViewReset forgets the page: on is whether there is one with the bridge now.
func homeViewReset(on bool) {
	homeView.mu.Lock()
	defer homeView.mu.Unlock()
	homeView.on = on
	homeView.claims, homeView.levels = nil, false
	homeView.show, homeView.waits, homeView.failed = nil, time.Time{}, false
	homeView.hostSaid, homeView.stateSaid, homeView.alarmsSaid = "", "", nil
}

func (d *Display) pageSays(args []string) {
	if len(args) == 0 {
		return
	}
	switch word, rest := args[0], args[1:]; word {
	case "on", "off":
		homeViewReset(word == "on")
	case "keeps":
		var claims []string
		for _, k := range rest {
			if (slices.Contains(addonapi.Keeps, k) || k == keepVolume) && !slices.Contains(claims, k) {
				claims = append(claims, k)
			}
		}
		homeView.mu.Lock()
		if !slices.Equal(claims, homeView.claims) {
			homeView.claims = claims
			homeView.show, homeView.waits, homeView.failed, homeView.fresh = nil, time.Time{}, false, true
		}
		homeView.mu.Unlock()
		slog.Info("screen: the app's page shows itself", "what", claims)
	case "kept":
		if len(rest) == 1 {
			if seq, err := strconv.ParseUint(rest[0], 10, 64); err == nil {
				homeViewKept(seq)
			}
		}
		return
	case "levels":
		homeView.mu.Lock()
		homeView.levels = len(rest) == 1 && rest[0] == "on"
		homeView.mu.Unlock()
		levelStart()
		return
	case "act":
		if len(rest) < 2 {
			return
		}
		value := ""
		if len(rest) > 2 {
			value = rest[2]
		}
		answer := "ok"
		if err := d.pageAct(rest[1], value); err != nil {
			answer = err.Error()
			slog.Warn("screen: the app's page was refused", "act", rest[1], "why", err)
		}
		tellOnce("ev_done " + rest[0] + " " + answer)
	default:
		return
	}
	d.wake()
}

// pageAct does what a page asks. What ends something goes the way of panel.act, which ends only what
// the page was asked to show. Nothing here opens the microphones against a mute.
func (d *Display) pageAct(name, value string) error {
	switch name {
	case addonapi.ActRingStop, addonapi.ActRingSnooze, addonapi.ActNotifyDismiss, addonapi.ActVoiceStop:
		homeView.mu.Lock()
		shown := slices.Clone(homeView.show)
		homeView.mu.Unlock()
		err := addonhost.PanelAct(name, shown)
		var refused *addonapi.Error
		if errors.As(err, &refused) {
			return errors.New(refused.Message)
		}
		return err
	case "voice.start":
		if muted, _ := mute.Get().MutedByUser(); muted {
			return errors.New("the microphone is muted")
		}
		voice.Get().Start(0)
	case "volume.set":
		level, err := strconv.ParseFloat(value, 64)
		if err != nil || !(level >= 0 && level <= 1) {
			return errors.New("level must be 0 to 1")
		}
		media.Get().Set(int(math.Round(level * media.VolumeSteps)))
	case "speaker.mute":
		if value != "on" && value != "off" {
			return errors.New("on must be true or false")
		}
		media.Get().Mute(value == "on")
	default:
		return errors.New("not something this device does")
	}
	return nil
}

func homeViewKept(seq uint64) {
	homeView.mu.Lock()
	defer homeView.mu.Unlock()
	switch {
	case seq == homeView.seq:
		homeView.waits = time.Time{}
	case seq < homeView.seq && !homeView.waits.IsZero():
		homeView.waits = homeView.sent // it answers: the newer ask has its own time
	}
}

func homeViewClaims() []string {
	homeView.mu.Lock()
	defer homeView.mu.Unlock()
	return slices.Clone(homeView.claims)
}

// pageShow is everything up now that the page claims.
func (d *Display) pageShow(s *scene, now time.Time, claims []string) []addonapi.KeptItem {
	d.mu.Lock()
	phase := d.view.Phase
	d.mu.Unlock()
	show := d.panelKeepShow(now, phase, claims)
	if slices.Contains(claims, keepVolume) && (s.showVolume || s.volSlider.open) {
		show = append(show, addonapi.KeptItem{What: keepVolume})
	}
	return show
}

// homeViewAsk puts show to the page and says what of it the page is left to show, which includes what it
// has been asked and may still answer, and whether the page is trusted with the screen at all.
func (d *Display) homeViewAsk(now time.Time, show []addonapi.KeptItem) (kept []string, trusted bool) {
	homeView.mu.Lock()
	defer homeView.mu.Unlock()
	if len(homeView.claims) == 0 {
		return nil, false
	}
	// The owner's switch: off, the page is asked to show nothing, and what it was showing is taken back.
	allowed := config.Get().Screen.HomeViewKeeps
	if !allowed {
		show = nil
	}
	if !homeView.waits.IsZero() && now.Sub(homeView.waits) > addonapi.PanelKeepWithin {
		homeView.failed, homeView.waits = true, time.Time{}
		slog.Warn("screen: the app's page did not confirm what it was to show; drawn here")
	}
	if homeView.failed {
		if len(show) > 0 {
			return nil, false
		}
		homeView.failed = false // idle again: it has another go
	}
	again := len(show) > 0 && homeView.waits.IsZero() && now.Sub(homeView.sent) >= addonapi.PanelKeepAskAgain
	if !slices.Equal(show, homeView.show) || again || homeView.fresh {
		homeView.seq++
		homeView.show, homeView.sent, homeView.fresh = slices.Clone(show), now, false
		ev := addonapi.PanelKeep{Seq: homeView.seq, Show: homeView.show}
		if len(show) == 0 {
			ev.Show, homeView.waits = []addonapi.KeptItem{}, time.Time{}
		} else {
			ev.WithinMs = int(addonapi.PanelKeepWithin.Milliseconds())
			if homeView.waits.IsZero() {
				homeView.waits = now
			}
			// A frame when the answer is due, and when it is to be asked again: a still screen draws none.
			time.AfterFunc(addonapi.PanelKeepWithin+20*time.Millisecond, d.wake)
			time.AfterFunc(addonapi.PanelKeepAskAgain+20*time.Millisecond, d.wake)
		}
		tellPage("keep", ev)
	}
	for _, it := range homeView.show {
		kept = append(kept, it.What)
	}
	return kept, allowed
}

// leftToThePage takes out of the scene what a page with the bridge stands in for, whether or not it is
// up: the screens here that only inform, and the surfaces a finger on the page never reaches. With
// voice among its claims the turn's words and the answer's pages are its as well.
func leftToThePage(s scene, claims []string) scene {
	s.showSheet, s.showDrawer, s.appsPop = false, false, false
	s.showCalendar, s.showAlert, s.showDash, s.showDeck, s.addonPage = false, false, false, false, nil
	if slices.Contains(claims, addonapi.KeepVoice) {
		s.showWeather, s.showRadar = false, false
	}
	return s
}

// withoutKept takes out of the scene what the page is showing.
func withoutKept(s scene, kept []string, now time.Time) scene {
	has := func(what string) bool { return slices.Contains(kept, what) }
	if has(addonapi.KeepVoice) {
		s.phase, s.cue, s.turnOver, s.eq, s.longer = "idle", "", false, nil, longerView{}
	}
	if has(addonapi.KeepTimer) {
		s.ring.timer = ""
	}
	if has(addonapi.KeepAlarm) {
		s.ring.alarm, s.alarms.Ringing, s.sunrise = nil, nil, 0
	}
	if has(addonapi.KeepNotify) {
		s.showNotification = false
	}
	if has(addonapi.KeepAnnounce) {
		s.showAnnouncement = false
	}
	if panelDoorKept(kept, now, s.camera) {
		s.showCamera = false
	}
	if has(keepVolume) {
		s.showVolume, s.volSlider.open = false, false
	}
	return s
}

// pageState is the device as a page is told it. The screen and the Wi-Fi read as an add-on reads them
// (addonapi.DeviceState).
type pageState struct {
	Volume       float64       `json:"volume"`
	SpeakerMuted bool          `json:"speaker_muted"`
	MicMuted     bool          `json:"mic_muted"`
	Screen       string        `json:"screen"` // on, dim or off
	Night        bool          `json:"night"`
	DND          bool          `json:"dnd"`
	HA           bool          `json:"ha"`
	WiFi         addonapi.WiFi `json:"wifi"`
	Battery      *int          `json:"battery,omitempty"` // percent, where the app reports one
	Charging     *bool         `json:"charging,omitempty"`
}

// homeViewEvents tells a page with the bridge what has changed, at the end of each frame.
func (d *Display) homeViewEvents() {
	homeView.mu.Lock()
	on := homeView.on
	homeView.mu.Unlock()
	if !on {
		return
	}
	now := time.Now()
	screen, _ := d.addonScreen()
	micMuted, _ := mute.Get().MutedByUser()
	down := d.link.down(now)
	state := pageState{
		Volume:       math.Round(100*float64(media.Get().Volume())/media.VolumeSteps) / 100,
		SpeakerMuted: media.Get().Muted(), MicMuted: micMuted, Screen: screen, Night: nightNow(now),
		DND: config.Quiet(), HA: down == linkUp, WiFi: addonapi.WiFi{Connected: down != linkNoWifi},
	}
	if percent, charging, ok := panelservice.Get().Battery(); ok {
		state.Battery, state.Charging = &percent, &charging
	}
	alarms := addonhost.Alarms()
	host := map[string]any{"name": config.Get().Device.Name, "can": homeViewActs}

	homeView.mu.Lock()
	defer homeView.mu.Unlock()
	if b, err := json.Marshal(host); err == nil && string(b) != homeView.hostSaid {
		homeView.hostSaid = string(b)
		tellPage("host", host)
	}
	if b, err := json.Marshal(state); err == nil && string(b) != homeView.stateSaid {
		homeView.stateSaid = string(b)
		tellPage("state", state)
	}
	if homeView.alarmsSaid == nil || !sameAlarms(*homeView.alarmsSaid, alarms) {
		homeView.alarmsSaid = &alarms
		tellPage("alarms", alarms)
	}
}

// sameAlarms is whether two listings say the same: a running timer's end, worked out anew each time,
// may wander by the second it was rounded to.
func sameAlarms(a, b addonapi.Alarms) bool {
	sameTimer := func(x, y addonapi.DeviceTimer) bool {
		if x.ID != y.ID || x.Seconds != y.Seconds || x.Label != y.Label || (x.Ends == "") != (y.Ends == "") {
			return false
		}
		if x.Ends == y.Ends {
			return true
		}
		ex, errX := time.Parse(time.RFC3339, x.Ends)
		ey, errY := time.Parse(time.RFC3339, y.Ends)
		return errX == nil && errY == nil && ex.Sub(ey).Abs() <= 2*time.Second
	}
	ja, errA := json.Marshal(a.Alarms)
	jb, errB := json.Marshal(b.Alarms)
	return errA == nil && errB == nil && string(ja) == string(jb) && slices.EqualFunc(a.Timers, b.Timers, sameTimer)
}

func levelled(phase string) bool {
	return phase == addonapi.VoiceListening || phase == addonapi.VoiceReplying
}

// homeViewVoice passes the voice on, with the words only while the device sends Home Assistant the words
// of a turn too (Send voice text), as an add-on gets them.
func homeViewVoice(st voice.State) {
	ev := addonapi.VoiceEvent{State: st.Phase}
	if !config.Get().Security.WordsKept {
		ev.Heard, ev.Reply = st.Heard, st.Reply
	}
	homeView.mu.Lock()
	homeView.phase = ev.State
	on := homeView.on
	homeView.mu.Unlock()
	if !on {
		return
	}
	tellPage("voice", ev)
	levelStart()
}

// levelStart reads the levels while there is a turn to read and a page that asked.
func levelStart() {
	homeView.mu.Lock()
	start := homeView.on && homeView.levels && !homeView.levelling && levelled(homeView.phase)
	homeView.levelling = homeView.levelling || start
	homeView.mu.Unlock()
	if start {
		go levelRun()
	}
}

func levelRun() {
	tick := time.NewTicker(levelEvery)
	defer tick.Stop()
	for range tick.C {
		homeView.mu.Lock()
		phase := homeView.phase
		homeView.levelling = homeView.on && homeView.levels && levelled(phase)
		run := homeView.levelling
		homeView.mu.Unlock()
		if !run {
			return
		}
		level := mic.Get().Level()
		if phase == addonapi.VoiceReplying {
			level = speaker.Get().SaidLevel()
		}
		b, err := json.Marshal(map[string]any{"state": phase, "level": math.Round(100*min(max(level, 0), 1)) / 100})
		if err == nil {
			tellOnce("ev_level " + string(b))
		}
	}
}
