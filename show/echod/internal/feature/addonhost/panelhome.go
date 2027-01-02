package addonhost

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Home views (panelhome1): the display's say in who is offered the panel as the home screen, passed on
// to the server, and a watch over an add-on that has the panel as that and draws nothing.

// SetPanelHome says which add-on is chosen as the home screen ("" for none); one no longer chosen gives
// the panel back at once.
func (h *Host) SetPanelHome(id string) { h.srv.SetPanelHome(id) }

// PanelHome is the id of the add-on that owns the panel as the home screen, or "".
func (h *Host) PanelHome() string { return h.srv.PanelHome() }

// OfferPanel offers the panel to the add-on chosen as the home screen, saying whether an offer went out;
// untouched is the screen having been left alone for a while.
func (h *Host) OfferPanel(id string, untouched bool) bool { return h.srv.OfferPanel(id, untouched) }

// OfferPanelFor is OfferPanel for something the home view is to show in the device's place.
func (h *Host) OfferPanelFor(id string, untouched bool) bool {
	return h.srv.OfferPanelFor(id, untouched)
}

// OfferPanelDark is OfferPanel on a dark screen, for the view to load its page behind it (paneldark1).
func (h *Host) OfferPanelDark(id string) bool { return h.srv.OfferPanelDark(id) }

// PanelDrawn is whether the home view's page has been drawn since the screen was last out.
func (h *Host) PanelDrawn(id string) bool { return h.srv.PanelDrawn(id) }

// PanelAwaited is whether the home view is still coming up and worth waiting for.
func (h *Host) PanelAwaited(id string) bool { return h.srv.PanelAwaited(id) }

// PanelSeatKept is whether id, whose panel was covered, has its compositor still.
func (h *Host) PanelSeatKept(id string) bool { return h.srv.PanelSeatKept(id) }

// PanelKeeps is whether the home view id can be asked to show anything in the device's place.
func (h *Host) PanelKeeps(id string) bool { return h.srv.PanelKeeps(id) }

// PanelAwake is whether the home view's page asks for the screen to stay awake (panelawake1).
func (h *Host) PanelAwake() bool { return h.srv.PanelAwake() }

// WithdrawPanelOffer takes back an open offer.
func (h *Host) WithdrawPanelOffer() { h.srv.WithdrawPanelOffer() }

// PanelKeptSeat is the add-on whose covered panel waits to come back (panelresume1), or "".
func (h *Host) PanelKeptSeat() string { return h.srv.PanelKeptSeat() }

// OfferResume offers it the panel again, saying whether an offer went out.
func (h *Host) OfferResume(id string) bool { return h.srv.OfferResume(id) }

// WithdrawResumeOffer takes back such an offer.
func (h *Host) WithdrawResumeOffer() { h.srv.WithdrawResumeOffer() }

// PanelTakingOffered reports whether id's panel.take answers an offer, with nobody having asked for it.
func (h *Host) PanelTakingOffered(id string) bool { return h.srv.PanelTakingOffered(id) }

// PanelClaims is what the home view id said it shows itself (panelkeep1).
func (h *Host) PanelClaims(id string) []string { return h.srv.PanelClaims(id) }

// PanelKeep tells the home view what to show in the device's place, saying whether it keeps the screen.
func (h *Host) PanelKeep(id string, show []addonapi.KeptItem) bool { return h.srv.PanelKeep(id, show) }

// Variables for tests, read when the host is given its panel.
var (
	// panelStallGrace is how long a home view has from getting the panel to opening it, and
	// panelStallPoll how often it is looked at after that.
	panelStallGrace = 20 * time.Second
	panelStallPoll  = 10 * time.Second
	// panelDrawnBy is whether a process of uid holds the display itself.
	panelDrawnBy = displayHeldBy
)

// watchStall gives the panel back from a home view that has it but holds no display device on two looks
// running: with nobody there to swipe it away, the screen would stay black. A compositor that died and
// is started again by its add-on has the time between two looks. A screen that is out shows nothing
// either way, so nothing is counted then (b.dark). It ends with stop.
func (b *panelBridge) watchStall(id string, uid uint32, stop <-chan struct{}) {
	wait := time.NewTimer(b.grace)
	defer wait.Stop()
	missed := 0
	for {
		select {
		case <-stop:
			return
		case <-wait.C:
		}
		wait.Reset(b.poll)
		if b.host.PanelHome() != id || b.disp.PanelVideoSuspendedFor(id) || b.dark != nil && b.dark(id) || b.drawnBy(uid) {
			missed = 0
			continue
		}
		if missed++; missed >= 2 {
			b.host.ReleasePanel(id, addonapi.PanelReasonStalled)
			return
		}
	}
}

// startWatch begins the stall watch of a lease, and stopWatch ends the one there is.
func (b *panelBridge) startWatch(id string, uid uint32) {
	b.stopWatch()
	stop := make(chan struct{})
	b.mu.Lock()
	b.stop = stop
	b.mu.Unlock()
	go b.watchStall(id, uid, stop)
}

func (b *panelBridge) stopWatch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		close(b.stop)
		b.stop = nil
	}
}

func displayHeldBy(uid uint32) bool {
	for _, pid := range panelHolderPIDs(uid) {
		dir := filepath.Join(panelProcDir, strconv.Itoa(pid))
		if procHoldsFD(filepath.Join(dir, "fd"), isDisplayTarget) || procMaps(filepath.Join(dir, "maps"), isDisplayTarget) {
			return true
		}
	}
	return false
}

// isDisplayTarget is whether target is what puts a picture on the panel: a DRM card or a framebuffer.
func isDisplayTarget(target string) bool {
	return strings.HasPrefix(target, "/dev/dri/card") || strings.HasPrefix(target, "/dev/fb") ||
		strings.HasPrefix(target, "/dev/graphics/fb")
}

// PausePanel has the home view stop drawing while the screen is out, saying whether it could.
func (h *Host) PausePanel(id string, pause bool) bool { return h.srv.PausePanel(id, pause) }
