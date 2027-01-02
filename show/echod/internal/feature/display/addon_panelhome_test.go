//go:build !dot

package display

import (
	"fmt"
	"strings"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/portal"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// homeTestHost is a panelTestHost that knows which add-on is the home screen.
type homeTestHost struct {
	panelTestHost
	home    string // chosen, as the display told it
	offered bool   // the take under way answers an offer
}

func (h *homeTestHost) SetPanelHome(id string) {
	h.mu.Lock()
	was := h.home
	h.home = id
	h.mu.Unlock()
	h.note("panel-home " + id)
	if was != "" {
		h.ReleasePanel(was, addonapi.PanelReasonUnchosen)
	}
}

func (h *homeTestHost) PanelHome() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.owner != "" && h.owner == h.home {
		return h.owner
	}
	return ""
}

func (h *homeTestHost) PanelTakingOffered(string) bool { return h.offered }
func (h *homeTestHost) WithdrawPanelOffer()            { h.note("withdraw") }

func (h *homeTestHost) said() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := strings.Join(h.calls, "; ")
	h.calls = nil
	return s
}

// homeDisplay is a lit display by day, untouched for an hour, with "wall" chosen as the home screen.
func homeDisplay(t *testing.T) (*Display, *homeTestHost, *notify.Notification) {
	t.Helper()
	fh, _, _ := useFaceHost(t)
	fh.addons = []addonhost.FaceAddon{{ID: "wall", Name: "Wall", Panel: true}, {ID: "clock", Name: "Clock"}}
	refreshAddonFaces()
	if err := config.Set().Screen().ClockStyle("addon:wall"); err != nil {
		t.Fatal(err)
	}
	h := &homeTestHost{}
	oldHost, oldNotify, oldDoorbell, oldPortal, oldYield, oldRevoke, oldReclaim := addonHost, panelNotifyCard, panelDoorbellUp, portalState, panelYield, panelRevoke, panelReclaim
	t.Cleanup(func() {
		addonHost, panelNotifyCard, panelDoorbellUp, portalState, panelYield, panelRevoke, panelReclaim = oldHost, oldNotify, oldDoorbell, oldPortal, oldYield, oldRevoke, oldReclaim
	})
	var card notify.Notification
	addonHost = func() screenHost { return h }
	panelNotifyCard = func() (notify.Notification, bool) { return card, card.Message != "" }
	panelDoorbellUp = func(time.Time) bool { return false }
	portalState = func() portal.State { return portal.State{} }
	panelYield = func(*screen.Device, uint32) (screen.PanelInfo, error) {
		return screen.PanelInfo{Kind: addonapi.PanelDRM, Device: "/dev/dri/card0"}, nil
	}
	panelRevoke = func(*screen.Device) {}
	panelReclaim = func(*screen.Device) {}
	d := &Display{on: true, poke: make(chan struct{}, 1), light: &esphome.Light{}, ceiling: 60, view: voice.State{Phase: "idle"}}
	d.touchedAt = time.Now().Add(-time.Hour)
	d.viewAt = d.touchedAt
	h.d = d
	if chosen := panelHomeChosen(); chosen != "wall" {
		t.Fatalf("panelHomeChosen = %q", chosen)
	}
	d.panelHomeBegin()
	if got := h.said(); got != "panel-home wall" {
		t.Fatalf("the host was told %q", got)
	}
	return d, h, &card
}

func (d *Display) up(h *homeTestHost, id string) {
	h.owner = id
	d.addon.panel.owner = id
}

// nightNowOn has it be night, with a night view of the device's own.
func nightNowOn(t *testing.T, on bool) {
	t.Helper()
	hours := ""
	if on {
		h := time.Now().Hour()
		hours = fmt.Sprintf("%d-%d", (h+23)%24, (h+2)%24)
	}
	if err := config.Set().Screen().Night(hours); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Screen().AtNightDark(false, false, on); err != nil {
		t.Fatal(err)
	}
	if nightNow(time.Now()) != on {
		t.Fatalf("nightNow is not %v", on)
	}
}

// The panel is offered from a free clock only, saying whether the screen has been left alone, and an
// offer goes back with the first frame that is not free.
func TestPanelHomeOffers(t *testing.T) {
	d, h, card := homeDisplay(t)
	frame := func(free bool) string {
		d.panelHomeBegin()
		d.panelHomeOffer(time.Now(), free)
		d.panelHomeSettle()
		return h.said()
	}
	if got := frame(true); got != "offer wall true" {
		t.Errorf("a free clock: %q", got)
	}
	if got := frame(false); got != "withdraw" {
		t.Errorf("a page over it: %q", got)
	}
	d.touchedAt = time.Now()
	if got := frame(true); got != "offer wall false" {
		t.Errorf("just touched: %q", got)
	}
	card.Message = "The wash is done"
	if got := frame(true); got != "withdraw" {
		t.Errorf("a notification up: %q", got)
	}
	card.Message = ""
	d.on = false
	if got := frame(true); got != "withdraw" {
		t.Errorf("a dark screen: %q", got)
	}
	d.on = true
	nightNowOn(t, true)
	if got := frame(true); got != "withdraw" {
		t.Errorf("at night: %q", got)
	}
	nightNowOn(t, false)
	unchooseHomeView(t, d)
	if got := frame(true); got != "panel-home ; " && got != "panel-home " {
		t.Errorf("unchosen: %q", got)
	}
	if got := frame(true); got != "" {
		t.Errorf("no home view chosen: %q", got)
	}
}

// Another choice takes the panel back in the next frame.
func TestPanelHomeUnchosenInTheNextFrame(t *testing.T) {
	d, h, _ := homeDisplay(t)
	d.up(h, "wall")
	unchooseHomeView(t, d)
	d.panelHomeBegin()
	if got := h.said(); got != "panel-home ; release-panel wall unchosen" {
		t.Errorf("the host was told %q", got)
	}
	if d.panelFrame(time.Now(), "idle", false) {
		t.Error("the frame leaves the panel alone")
	}
}

// A notification takes the panel from a home view, and not from an add-on opened by hand; nor does it
// count as a touch.
func TestPanelHomeGivesWayToANotice(t *testing.T) {
	d, h, card := homeDisplay(t)
	touched := d.touchedAt
	d.up(h, "wall")
	if !d.panelFrame(time.Now(), "idle", false) {
		t.Fatal("the home view lost the panel for nothing")
	}
	card.Message = "The wash is done"
	if d.panelFrame(time.Now(), "idle", false) {
		t.Fatal("the notification is not seen")
	}
	if got := h.said(); got != "release-panel wall preempted" {
		t.Errorf("%q", got)
	}
	if !d.touchedAt.Equal(touched) {
		t.Error("the notification counted as a touch")
	}
	d.up(h, "game")
	if !d.panelFrame(time.Now(), "idle", false) {
		t.Errorf("a game opened by hand lost the panel: %q", h.said())
	}
}

// The night takes the panel from a home view nobody is using, and has the screen at once; or puts the screen
// out under it, where the view stays loaded behind a dark screen.
func TestPanelHomeGivesWayToTheNight(t *testing.T) {
	d, h, _ := homeDisplay(t)
	nightNowOn(t, true)
	d.up(h, "wall")
	d.touchedAt = time.Now()
	if !d.panelFrame(time.Now(), "idle", false) {
		t.Fatalf("taken from somebody using it: %q", h.said())
	}
	d.touchedAt = time.Now().Add(-2 * nightIdle)
	kept := d.panelFrame(time.Now(), "idle", false)
	if kept != d.panelNightOut() {
		t.Fatalf("the view has the panel in the night: %v", kept)
	}
	if got := h.said(); !kept && got != "release-panel wall night" || kept && got != "" {
		t.Errorf("%q", got)
	}
	if !kept {
		d.night(time.Now(), true, d.view)
	}
	if d.on {
		t.Error("the night did not put the screen out after it")
	}
	d.on = true
	d.up(h, "game")
	d.touchedAt = time.Now().Add(-2 * nightIdle)
	if !d.panelFrame(time.Now(), "idle", false) {
		t.Errorf("a game opened by hand lost the panel to the night: %q", h.said())
	}
}

// A take that answers an offer lights no screen and counts as no touch, and is refused where the offer
// would not have been made; one somebody asked for does as ever.
func TestPanelHomeTake(t *testing.T) {
	d, h, card := homeDisplay(t)
	touched := d.touchedAt
	h.offered = true
	if _, err := d.takePanel("wall", 30002); err != nil {
		t.Fatal(err)
	}
	if !d.touchedAt.Equal(touched) {
		t.Error("the take counted as a touch")
	}
	d.addon.panel.owner = ""

	card.Message = "The wash is done"
	if _, err := d.takePanel("wall", 30002); addonapi.CodeOf(err) != addonapi.CodeBusy {
		t.Errorf("over a notification: %v", err)
	}
	card.Message = ""
	d.on = false
	if _, err := d.takePanel("wall", 30002); (err == nil) != d.panelLoadsDark() || d.on {
		t.Errorf("a dark screen: %v, lit %v", err, d.on)
	}
	d.addon.panel.owner = ""
	h.offered = false
	if _, err := d.takePanel("wall", 30002); err != nil || !d.on {
		t.Errorf("a tap on its tile: %v, lit %v", err, d.on)
	}
}
