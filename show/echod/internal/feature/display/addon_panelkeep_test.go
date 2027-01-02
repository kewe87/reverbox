//go:build !dot

package display

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/announce"
	"github.com/HuskerMinion/techo5/echod/internal/feature/firstrun"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/portal"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

// The tests here run the display's frames against the API's own server, with an add-on connected to it
// over its socket, and the device's own host in front of it (addonhost.Over), as on the device: a stand-in
// host of the test's own would have every method the screen asks for, whether the real one does or not.

type keepPanel struct{ d *Display }

func (p keepPanel) Take(id string, uid uint32) (addonapi.PanelLease, error) {
	return p.d.takePanel(id, uid)
}
func (p keepPanel) Release(id string, _ uint32, _ bool) {
	p.d.revokePanel(id)
	p.d.releasePanel(id)
}
func (keepPanel) AudioStream(context.Context, string, io.Reader) {}

// keepDevice is as much of the device as these tests reach.
type keepDevice struct{ serve.Device }

func (keepDevice) Info() addonapi.Device                                    { return addonapi.Device{} }
func (keepDevice) Settings(string) map[string]any                           { return nil }
func (keepDevice) Connected() bool                                          { return true }
func (keepDevice) Quiet() bool                                              { return false }
func (keepDevice) SetAwake(bool)                                            {}
func (keepDevice) Timers(string) []addonapi.Timer                           { return nil }
func (keepDevice) MediaStatus(string) addonapi.MediaState                   { return addonapi.MediaState{} }
func (keepDevice) Media(string, string, addonapi.MediaPlay) (string, error) { return "", nil }
func (keepDevice) NowPlaying(string, addonapi.NowPlaying) error             { return nil }

// keepRig is homeDisplay with "wall" connected, offered the panel and up on it.
type keepRig struct {
	t    *testing.T
	d    *Display
	srv  *serve.Server
	c    *addonapi.Client
	card *notify.Notification
	// ringing is whether the board says something rings, as the display's own frames would pass it on.
	ringing bool

	mu  sync.Mutex
	now time.Time
}

func (r *keepRig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

// advance moves the server's clock on: the display's frames take the real one.
func (r *keepRig) advance(by time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(by)
	r.mu.Unlock()
}

func keepContext(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

// keepDisplay has the add-on take the panel saying claims, its page on the display; with none, as one that
// does not know the level.
func keepDisplay(t *testing.T, claims ...string) *keepRig {
	t.Helper()
	d, _, card := homeDisplay(t)
	if err := config.Set().Screen().HomeViewKeeps(true); err != nil {
		t.Fatal(err)
	}
	oldAnnounce, oldView, oldDoor, oldRings := panelAnnouncement, panelCameraView, panelDoorCamera, panelKeepRingsNow
	t.Cleanup(func() {
		panelAnnouncement, panelCameraView, panelDoorCamera, panelKeepRingsNow = oldAnnounce, oldView, oldDoor, oldRings
		_ = config.Set().Screen().HomeViewKeeps(false)
	})
	panelAnnouncement = func() (announce.Message, bool) { return announce.Message{}, false }
	panelCameraView = func() (home.CameraView, bool) { return home.CameraView{}, false }
	panelDoorCamera = func(time.Time) (string, bool) { return "", false }
	panelKeepRingsNow = func(*Display, time.Time) (string, *alarm.Ring, bool) { return "", nil, false }

	dir, err := os.MkdirTemp("", "keep") // short: a Unix socket's path is held to 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r := &keepRig{t: t, d: d, card: card, now: time.Now()}
	r.srv = serve.New(filepath.Join(dir, "run"), keepDevice{}, func(uint32) bool { return true })
	r.srv.Chown = func(string, int) error { return nil }
	r.srv.Now = r.clock
	r.srv.SetPanel(keepPanel{d})
	path, err := r.srv.Open(serve.Grant{ID: "wall", UID: uint32(os.Getuid()), Keeps: addonapi.Keeps,
		Caps:     []string{addonapi.CapScreen, addonapi.CapPanel, addonapi.CapPanelHome, addonapi.CapPanelKeep, addonapi.CapVoiceEvents, addonapi.CapCommands},
		Commands: []addonapi.Command{{Name: "start"}, {Name: "open"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.srv.Close("wall") })
	host := addonhost.Over(r.srv)
	addonHost = func() screenHost { return host } // homeDisplay puts the old one back
	d.addon.homeTold = ""
	d.panelHomeBegin()

	r.c, err = addonapi.Dial(keepContext(t), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.c.Close() })
	panels := r.c.WatchPanel()
	d.panelHomeOffer(time.Now(), true)
	select {
	case ev := <-panels:
		if ev.Event != addonapi.EventPanelOffer {
			t.Fatalf("%+v, not an offer", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no offer")
	}
	if len(claims) == 0 {
		_, err = r.c.PanelTake(keepContext(t))
	} else {
		_, err = r.c.PanelTakeKeeping(keepContext(t), claims...)
	}
	if err != nil {
		t.Fatalf("panel.take: %v", err)
	}
	r.drawn()
	return r
}

// drawn has the add-on say that its page is on the display.
func (r *keepRig) drawn() {
	r.t.Helper()
	if err := r.c.PanelDrawn(keepContext(r.t)); err != nil {
		r.t.Fatalf("panel.drawn: %v", err)
	}
}

// frame is one frame of the display's in voice phase: whether the add-on keeps the panel in it.
func (r *keepRig) frame(phase string) bool {
	return r.d.panelFrame(time.Now(), phase, r.ringing || r.d.panelKeepBoard(time.Now()))
}

// asked is the next panel.keep the add-on is sent.
func (r *keepRig) asked() addonapi.PanelKeep {
	r.t.Helper()
	for {
		select {
		case ev := <-r.c.Events():
			if ev.Event != addonapi.EventPanelKeep {
				continue
			}
			var k addonapi.PanelKeep
			if err := ev.Decode(&k); err != nil {
				r.t.Fatal(err)
			}
			return k
		case <-time.After(5 * time.Second):
			r.t.Fatal("no panel.keep")
		}
	}
}

func (r *keepRig) answer(k addonapi.PanelKeep) {
	r.t.Helper()
	if err := r.c.PanelKept(keepContext(r.t), k.Seq); err != nil {
		r.t.Fatal(err)
	}
}

// keepOccasions put up each thing a home view can show itself, as the device would have it.
var keepOccasions = []struct {
	name  string
	phase string
	up    func(r *keepRig)
	item  addonapi.KeptItem
}{
	{"a voice turn", "listening", func(*keepRig) {}, addonapi.KeptItem{What: addonapi.KeepVoice}},
	{"a timer", "idle", func(r *keepRig) {
		r.ringing = true
		panelKeepRingsNow = func(*Display, time.Time) (string, *alarm.Ring, bool) { return "pasta", nil, false }
	}, addonapi.KeptItem{What: addonapi.KeepTimer, Label: "pasta"}},
	{"an alarm", "idle", func(r *keepRig) {
		r.ringing = true
		panelKeepRingsNow = func(*Display, time.Time) (string, *alarm.Ring, bool) { return "", &alarm.Ring{Label: "Work"}, false }
	}, addonapi.KeptItem{What: addonapi.KeepAlarm, Label: "Work"}},
	{"a notification", "idle", func(r *keepRig) {
		*r.card = notify.Notification{Title: "Washer", Message: "Done", Icon: "mdi:washing-machine"}
	}, addonapi.KeptItem{What: addonapi.KeepNotify, Title: "Washer", Message: "Done", Icon: "mdi:washing-machine"}},
	{"an announcement", "idle", func(*keepRig) {
		panelAnnouncement = func() (announce.Message, bool) { return announce.Message{From: "Kitchen", Text: "Dinner"}, true }
	}, addonapi.KeptItem{What: addonapi.KeepAnnounce, From: "Kitchen", Message: "Dinner"}},
	{"the doorbell", "idle", func(*keepRig) {
		panelDoorbellUp = func(time.Time) bool { return true }
		panelDoorCamera = func(time.Time) (string, bool) { return "camera.door", true }
		panelCameraView = func() (home.CameraView, bool) { return home.CameraView{Entity: "camera.door"}, true }
	}, addonapi.KeptItem{What: addonapi.KeepDoorbell, Camera: "camera.door"}},
}

// A view that claims an occasion and answers keeps the screen over it, is told what is up, and is told
// when it is over.
func TestPanelKeepKeepsTheScreen(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t, addonapi.Keeps...)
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

// (a) Without the answer the device draws it itself.
func TestPanelKeepUnansweredIsTheDevicesAgain(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t, addonapi.Keeps...)
			o.up(r)
			if !r.frame(o.phase) {
				t.Fatal("the screen went back at once")
			}
			r.advance(addonapi.PanelKeepWithin + time.Millisecond)
			if r.frame(o.phase) || r.srv.PanelOwner() != "" {
				t.Fatal("kept without an answer")
			}
		})
	}
}

// (b) A view that goes away in the middle of a turn leaves the screen to the device.
func TestPanelKeepViewGoneMidTurn(t *testing.T) {
	r := keepDisplay(t, addonapi.KeepVoice)
	if !r.frame("listening") {
		t.Fatal("the screen went back")
	}
	r.answer(r.asked())
	r.c.Close()
	for end := time.Now().Add(5 * time.Second); r.frame("replying"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a view that is gone keeps the screen")
		}
	}
	if r.srv.PanelOwner() != "" {
		t.Fatal("the panel is still its")
	}
}

// (d) A view that hangs while something rings loses the screen, and the ring goes on until it is ended
// as ever.
func TestPanelKeepHungViewLeavesTheRing(t *testing.T) {
	rings := panelKeepRingsNow
	r := keepDisplay(t, addonapi.Keeps...)
	panelKeepRingsNow = rings // the device's own, for a ring of its own
	run, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = timer.Get().Run(run) }()
	t.Cleanup(func() { timer.Get().Stop(); stop(); <-done })
	timer.Get().Start("pasta", 10*time.Millisecond)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, up := timer.Get().RingingName(); up {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the timer never rang")
		}
	}
	r.ringing = true
	if !r.frame("idle") {
		t.Fatal("the screen went back at once")
	}
	r.advance(addonapi.PanelKeepWithin + time.Millisecond)
	if r.frame("idle") {
		t.Fatal("a hung view keeps the screen over a ring")
	}
	if name, up := timer.Get().RingingName(); !up || name != "pasta" {
		t.Fatalf("the ring is %q, %v: it stopped with the view", name, up)
	}
	ring.End() // as a button does, and the words to the assistant
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, up := timer.Get().RingingName(); !up {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the ring could not be ended")
		}
	}
}

// Setup, the hotspot, the PIN and what is asked or has to be answered at the device take the screen from a
// view that claims everything and answers.
func TestPanelKeepNeverTheDevices(t *testing.T) {
	note := func(n notify.Notification) func(*keepRig) { return func(r *keepRig) { *r.card = n } }
	for name, up := range map[string]func(r *keepRig){
		"the hotspot": func(*keepRig) {
			portalState = func() portal.State { return portal.State{Hotspot: portal.Hotspot{Phase: portal.Starting}} }
		},
		"a network's sign-in page": func(*keepRig) { portalState = func() portal.State { return portal.State{Detected: true} } },
		"a PIN asked": func(r *keepRig) {
			openPINAsk("test", nil)
			r.t.Cleanup(func() {
				pinPad.mu.Lock()
				pinPad.open, pinPad.forAsk = false, false
				pinPad.mu.Unlock()
			})
		},
		"first run": func(r *keepRig) {
			if err := config.Set().FirstRun().Settle(false); err != nil {
				r.t.Fatal(err)
			}
			firstrun.ResetForTests()
			r.t.Cleanup(func() {
				firstrun.ResetForTests()
				_ = config.Set().FirstRun().Finish()
			})
		},
		"a critical notification": note(notify.Notification{Message: "Smoke", Critical: true}),
		"a question":              note(notify.Notification{Message: "Lock it?", Buttons: []notify.Button{{}}}),
		"an alarm not claimed beside a timer": func(r *keepRig) {
			r.ringing = true
			panelKeepRingsNow = func(*Display, time.Time) (string, *alarm.Ring, bool) { return "pasta", &alarm.Ring{}, false }
		},
	} {
		t.Run(name, func(t *testing.T) {
			claims := addonapi.Keeps
			if name == "an alarm not claimed beside a timer" && asksAllOfTheView {
				t.Skip("this edition asks the view for all of it")
			}
			if name == "an alarm not claimed beside a timer" {
				claims = []string{addonapi.KeepTimer, addonapi.KeepNotify}
			}
			r := keepDisplay(t, claims...)
			if !r.frame("idle") {
				t.Fatal("the screen went back with nothing up")
			}
			r.t = t
			up(r)
			if r.frame("idle") {
				t.Fatal("the view keeps the screen")
			}
		})
	}
}

// At night a view that claims the night stays, at the night light's level until it is touched, and is
// offered the panel then; a screen that goes dark at night goes dark.
func TestPanelKeepNight(t *testing.T) {
	night := func(t *testing.T, light bool) {
		t.Helper()
		nightNowOn(t, true)
		if err := config.Set().Screen().AtNightDark(light, light, !light); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { nightNowOn(t, false) })
	}
	glows := func(d *Display) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.nightGlow
	}

	r := keepDisplay(t, addonapi.KeepNight)
	night(t, true)
	if !r.frame("idle") || !glows(r.d) {
		t.Fatal("the night took the screen, or did not dim it")
	}
	r.answer(r.asked())
	if reason := r.d.panelHomeRefused(time.Now()); reason != "" {
		t.Errorf("not to be offered at night: %s", reason)
	}
	r.d.mu.Lock()
	r.d.touchedAt = time.Now()
	r.d.mu.Unlock()
	if !r.frame("idle") || glows(r.d) {
		t.Fatal("a touch did not bring it up")
	}

	t.Run("dark", func(t *testing.T) {
		r := keepDisplay(t, addonapi.KeepNight)
		night(t, false)
		if r.frame("idle") {
			t.Fatal("a view stays up in a night that puts the screen out")
		}
	})
}
