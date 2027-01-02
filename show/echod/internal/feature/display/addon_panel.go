//go:build !dot

package display

import (
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/feature/btaudio"
	"github.com/HuskerMinion/techo5/echod/internal/feature/doorbell"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/portal"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/feature/video"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
	"github.com/HuskerMinion/techo5/echod/internal/lib/input"
	"github.com/HuskerMinion/techo5/echod/internal/lib/keepawake"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Direct panel handoff ("panel1"): an add-on takes the whole display (DRM master or framebuffer)
// while the daemon stops painting, keeps the backlight lit, forwards calibrated touches and maps a
// swipe down from the top bezel back to TECHO5, and reclaims the panel at once whenever a voice
// turn, a ring, a doorbell, a call, a PIN prompt, a setup let-in, a network sign-in or a critical
// notice needs the screen.

const (
	panelTopEdge   = 20
	panelSwipeExit = 72
	panelTapDrift  = 24
	panelEdgeHold  = 220 * time.Millisecond
)

var (
	panelNotifyCard = func() (notify.Notification, bool) { return notify.Get().Card() }
	panelDoorbellUp = func(now time.Time) bool {
		st := doorbell.Get().Status()
		if st.Camera == "" || st.LastPress.IsZero() || now.Sub(st.LastPress) >= time.Minute {
			return false
		}
		if now.Sub(st.LastPress) < 2*time.Second {
			return true
		}
		v, ok := home.Get().Camera()
		return ok && v.Entity == st.Camera
	}
	panelExitChime = func() { speaker.Sound().Chime(speaker.ButtonSound()) }
	panelYield     = func(dev *screen.Device, uid uint32) (screen.PanelInfo, error) {
		if dev == nil {
			return screen.PanelInfo{Kind: addonapi.PanelFBDev, Device: "/dev/fb0", Width: 960, Height: 480}, nil
		}
		return dev.Yield(uid)
	}
	panelRevoke = func(dev *screen.Device) {
		if dev != nil {
			dev.Revoke()
		}
	}
	panelReclaim = func(dev *screen.Device) {
		if dev != nil {
			dev.Reclaim()
		}
	}
	panelSuspendForVideo = func(dev *screen.Device) error {
		if dev == nil {
			return nil
		}
		return dev.SuspendForVideo()
	}
	panelResumeFromVideo = func(dev *screen.Device) {
		if dev != nil {
			dev.ResumeFromVideo()
		}
	}
	// panelStreamControls is whether the add-on's hardware video takes the video page's controls
	// (video.State.Controls): then a tap is the video page's (gesture), not the end of the stream.
	panelStreamControls = func() bool { return video.Get().State().Controls }
	panelVideoTap       = func(h screenHost, id string) {
		go h.VideoStreamTap(id)
	}
	panelStreamActive = func() bool {
		st := video.Get().State()
		return st.Active() && st.Stream
	}
)

type panelFinger struct {
	down       bool
	forwarded  bool
	edgeActive bool
	seq        uint64
	x0, y0     int
	lastX      int
	lastY      int
	edgeTimer  *time.Timer
}

type addonPanelUI struct {
	emitMu         sync.Mutex
	mu             sync.Mutex
	btOnce         sync.Once
	owner          string
	uid            uint32
	lastUID        uint32
	edgeSeq        uint64
	inputs         []addonapi.PanelInput
	grabbed        map[string]*input.Device
	btWake         chan struct{}
	swallowing     bool
	wakingDark     bool
	videoSuspended bool
	paused         bool          // the home view stopped drawing, the screen being out (panelHomeDark)
	heldUntil      atomic.Int64  // until when the light waits for the home view's picture, Unix nanoseconds; 0 for not
	quiet          bool          // the release under way is the device's own, from a home view: not a touch
	home           homeViewState // the frame loop's alone
	awake          awakeRun      // how long the home view's page has kept the screen awake (addon_panelawake.go)
	fingers        [touch.MaxContacts]panelFinger
}

func (d *Display) panelInitBT() {
	d.addon.panel.btOnce.Do(func() {
		screen.AllowInputAddress = btaudio.IsAllowedInputAddress
		d.addon.panel.mu.Lock()
		d.addon.panel.btWake = make(chan struct{}, 1)
		d.addon.panel.mu.Unlock()
		btaudio.Get().Changed.Listen(func(btaudio.State) { d.pokeBTInputs() })
	})
}

func (d *Display) panelStart() {
	d.panelInitBT()
	if !addons.Here {
		return
	}
	addonhost.Get().SetPanel(addonPanelSink{d})
	addonhost.Get().SetCameraScreen(addonCameraScreen{d})
}

// addonCameraScreen is the display's side of an add-on's camera view (addonhost.CameraScreen).
type addonCameraScreen struct{ d *Display }

func (k addonCameraScreen) CameraSeen(asked bool) bool {
	k.d.mu.Lock()
	lit := k.d.on || asked && k.d.nightDark
	k.d.mu.Unlock()
	return lit && !k.d.addonCameraBusy()
}

func (k addonCameraScreen) CameraAsked() { k.d.addonAskedAtNight() }

// addonCameraUp is whether an add-on's camera view is up: the night does not put the screen out under it,
// which somebody asked for and may be watching for hours. It dims it as it does any camera.
func addonCameraUp() bool {
	v, up := home.Get().Camera()
	return up && v.Addon != ""
}

// addonCameraBusy is whether something of the device's own has the screen, over which no camera view goes
// up for an add-on and no still is taken of one: what keeps the panel from an add-on but for a voice turn,
// which is what asks for a camera. A doorbell's view is a view that is not the add-on's, which home sees to.
func (d *Display) addonCameraBusy() bool {
	_, board := d.panelBusyNow(time.Now())
	st := portalState()
	if board || asksAtDevice() || pinIsOpen() || st.Detected || st.Hotspot.Phase != portal.Off {
		return true
	}
	n, up := panelNotifyCard()
	return up && keptOverHeld(n)
}

type addonPanelSink struct{ d *Display }

func (k addonPanelSink) TakePanel(id string, uid uint32) (addonapi.PanelLease, error) {
	return k.d.takePanel(id, uid)
}

func (k addonPanelSink) RevokePanel(id string) {
	k.d.revokePanel(id)
}

func (k addonPanelSink) ReleasePanel(id string) {
	k.d.releasePanel(id)
}

func (k addonPanelSink) SuspendPanelForVideo(id string, allow func() bool) error {
	return k.d.suspendPanelForVideo(id, allow)
}

func (k addonPanelSink) ResumePanelFromVideo(id string, allow func() bool) {
	k.d.resumePanelFromVideo(id, allow)
}

func (k addonPanelSink) PanelVideoSuspendedFor(id string) bool {
	return k.d.panelVideoSuspendedFor(id)
}

func (d *Display) takePanel(id string, uid uint32) (addonapi.PanelLease, error) {
	now := time.Now()
	phase, boardBusy := d.panelBusyNow(now)
	// Taken on an offer (addon_panelhome.go), with nobody at the screen: it lights nothing, counts as no
	// touch, and comes after everything the offer waited for.
	h := addonHost()
	offered := h != nil && h.PanelTakingOffered(id)
	var due []string
	if offered {
		due = d.panelKeepDue(now, phase)
		phase, boardBusy = d.keptOut(now, phase, boardBusy, due)
	}
	if reason := panelPreemptReason(now, phase, boardBusy, due...); reason != "" {
		return addonapi.PanelLease{}, addonapi.Errorf(addonapi.CodeBusy, "the screen is busy (%s)", reason)
	}
	if offered {
		if reason := d.panelTakeRefused(now); reason != "" {
			return addonapi.PanelLease{}, addonapi.Errorf(addonapi.CodeBusy, "the screen is busy (%s)", reason)
		}
	}
	closePIN()
	d.seekLifted()
	d.stepperStop()
	d.pressClear()
	d.mu.Lock()
	// Leaving the add-on's launcher page down means exiting the full-screen panel lands cleanly on
	// the clock rather than reopening the tile that launched it.
	if d.addon.page == id {
		d.addon.page, d.addon.keeps = "", false
	}
	glow := d.nightGlow
	dark := d.nightDark && !d.on
	off := !d.on && !dark
	if !offered {
		d.touchedAt = now
	}
	d.mu.Unlock()

	switch {
	case offered:
	case dark:
		d.addonLightNight()
	case glow:
		d.addonLiftNight()
	case off:
		d.apply(true, d.ceilingOrDefault(), false)
	}
	if !offered {
		d.addonClearIdleDim(now)
	}

	d.mu.Lock()
	dev := d.dev
	d.mu.Unlock()

	d.addon.panel.mu.Lock()
	d.addon.panel.closeGrabbedLocked()
	info, err := panelYield(dev, uid)
	if err != nil {
		d.addon.panel.mu.Unlock()
		d.pokeBTInputs()
		return addonapi.PanelLease{}, addonapi.Errorf(addonapi.CodeUnavailable, "%v", err)
	}
	d.addon.panel.owner = id
	d.addon.panel.uid = uid
	d.addon.panel.lastUID = uid
	d.addon.panel.inputs = slices.Clone(info.Inputs)
	d.addon.panel.swallowing = false
	d.addon.panel.wakingDark = false
	d.addon.panel.videoSuspended = false
	d.addon.panel.paused = false
	d.handBack.Store(true)
	d.addon.panel.resetEdgeLocked()
	d.addon.panel.mu.Unlock()

	switch {
	case !offered:
		startLoading(dev)
	case !panelComesBack(h, id):
		startGround(dev) // no start picture in the clock's place
	}
	if offered {
		d.wake() // on a dark screen the next frame may be far off, and the view is to be told of the dark
	}
	slog.Info("display: yielded panel to add-on", "addon", id, "kind", info.Kind, "device", info.Device, "inputs", len(info.Inputs))
	return addonapi.PanelLease{
		Kind:       info.Kind,
		Device:     info.Device,
		RenderNode: info.RenderNode,
		Connector:  info.Connector,
		Width:      info.Width,
		Height:     info.Height,
		Rotation:   info.Rotation,
		Inputs:     info.Inputs,
	}, nil
}

// panelComesBack is whether id, taking the panel, has its compositor from before: its page is back in a
// moment, and what is on the screen stays until then.
func panelComesBack(h screenHost, id string) bool {
	k, ok := h.(interface{ PanelSeatKept(id string) bool })
	return ok && k.PanelSeatKept(id)
}

func (d *Display) revokePanel(_ string) {
	d.mu.Lock()
	dev := d.dev
	d.mu.Unlock()
	d.addon.panel.mu.Lock()
	if d.addon.panel.uid != 0 {
		d.addon.panel.lastUID = d.addon.panel.uid
		d.addon.panel.uid = 0
	}
	panelRevoke(dev)
	d.addon.panel.mu.Unlock()
}

func (d *Display) releasePanel(id string) {
	d.mu.Lock()
	dev := d.dev
	d.mu.Unlock()
	d.addon.panel.mu.Lock()
	prevUID := max(d.addon.panel.uid, d.addon.panel.lastUID)
	if d.addon.panel.owner != "" && (id == "" || d.addon.panel.owner == id) {
		d.addon.panel.owner = ""
		d.addon.panel.uid = 0
		d.addon.panel.lastUID = 0
		d.addon.panel.inputs = nil
	}
	d.addon.panel.wakingDark = false
	d.addon.panel.videoSuspended = false
	d.addon.panel.paused = false
	quiet := d.addon.panel.quiet
	d.addon.panel.quiet = false
	d.handBack.Store(true)
	d.addon.panel.resetEdgeLocked()
	panelReclaim(dev)
	d.addon.panel.mu.Unlock()
	d.regrabBTInputsAfterRelease(prevUID)
	d.pokeBTInputs()

	if !quiet {
		d.mu.Lock()
		d.touchedAt = time.Now()
		d.mu.Unlock()
	}
	d.wake()
}

func (d *Display) suspendPanelForVideo(id string, allow func() bool) error {
	d.mu.Lock()
	dev := d.dev
	d.mu.Unlock()
	d.addon.panel.mu.Lock()
	if id == "" || d.addon.panel.owner != id || (allow != nil && !allow()) {
		d.addon.panel.mu.Unlock()
		return errors.New("display: add-on does not own the panel")
	}
	if d.addon.panel.videoSuspended {
		d.addon.panel.mu.Unlock()
		return nil
	}
	if err := panelSuspendForVideo(dev); err != nil {
		d.addon.panel.mu.Unlock()
		return err
	}
	d.addon.panel.videoSuspended = true
	d.addon.panel.resetEdgeLocked()
	d.addon.panel.mu.Unlock()
	// Do not wake Display.Run() yet: PlayStream emits video.Changed as soon as the stream session
	// is installed, avoiding a frame tick before the stream is active.
	return nil
}

func (d *Display) resumePanelFromVideo(id string, allow func() bool) {
	d.mu.Lock()
	dev := d.dev
	d.mu.Unlock()
	d.addon.panel.mu.Lock()
	if !d.addon.panel.videoSuspended || (id != "" && d.addon.panel.owner != id) || (allow != nil && !allow()) {
		d.addon.panel.mu.Unlock()
		return
	}
	// Wake any active paintVideo loop and release techo5-gpu (keeping panel.mu -> dev.yieldMu
	// lock order) before clearing videoSuspended so a mid-frame Display.frame() cannot observe
	// videoSuspended == false while techo5-gpu still holds DRM master.
	d.wake()
	panelResumeFromVideo(dev)
	d.addon.panel.videoSuspended = false
	d.handBack.Store(true)
	d.addon.panel.resetEdgeLocked()
	d.addon.panel.mu.Unlock()
}

func (d *Display) panelVideoSuspended() bool {
	d.addon.panel.mu.Lock()
	defer d.addon.panel.mu.Unlock()
	return d.addon.panel.videoSuspended
}

func (d *Display) panelVideoSuspendedFor(id string) bool {
	d.addon.panel.mu.Lock()
	defer d.addon.panel.mu.Unlock()
	return id != "" && d.addon.panel.owner == id && d.addon.panel.videoSuspended
}

func (p *addonPanelUI) resetFingerEdgeLocked(id int) {
	pf := &p.fingers[id]
	pf.edgeActive = false
	if pf.edgeTimer != nil {
		pf.edgeTimer.Stop()
		pf.edgeTimer = nil
	}
}

func (p *addonPanelUI) resetEdgeLocked() {
	for i := range p.fingers {
		p.resetFingerEdgeLocked(i)
		p.fingers[i] = panelFinger{}
	}
}

// panelFingerUp clears any post-exit touch swallow once the touchscreen's Down(false) arrives
// after ContactUp and all gesture hooks for that finger have fired, waking the display loop
// when swallowing ends so guards gated on panelActive re-evaluate without waiting for a tick.
func (d *Display) panelFingerUp() {
	d.addon.panel.mu.Lock()
	wasSwallowing := d.addon.panel.swallowing
	d.addon.panel.swallowing = false
	d.addon.panel.wakingDark = false
	d.addon.panel.mu.Unlock()
	if wasSwallowing {
		d.wake()
	}
}

// panelOwned reports whether an add-on owns the panel or a lease handoff/release is in flight.
// Draw and video-scene guards use this instead of panelActive so TECHO5 paints the reclaimed
// screen right away after a top-edge swipe exit even while the exiting finger is still swallowed.
func (d *Display) panelOwned() bool {
	d.addon.panel.mu.Lock()
	own := d.addon.panel.owner
	d.addon.panel.mu.Unlock()
	if own != "" {
		return true
	}
	h := addonHost()
	return h != nil && (h.PanelOwner() != "" || h.PanelTaking() != "" || h.PanelReleasing())
}

// panelActive reports whether panel ownership or post-exit touch swallowing is active.
// Touch/gesture suppression and night/busy guards use this so the rest of an exiting swipe
// cannot trigger TECHO5 gestures or dim the screen before the finger lifts.
func (d *Display) panelActive() bool {
	d.addon.panel.mu.Lock()
	own, swallow := d.addon.panel.owner, d.addon.panel.swallowing
	d.addon.panel.mu.Unlock()
	if own != "" || swallow {
		return true
	}
	h := addonHost()
	return h != nil && (h.PanelOwner() != "" || h.PanelTaking() != "" || h.PanelReleasing())
}

func panelPreemptReason(now time.Time, voicePhase string, boardBusy bool, kept ...string) string {
	if voicePhase != "" && voicePhase != "idle" {
		return addonapi.PanelReasonVoice
	}
	st := portalState()
	if boardBusy || panelDoorbellUp(now) && !slices.Contains(kept, addonapi.KeepDoorbell) || asksAtDevice() || pinIsOpen() || st.Detected || st.Hotspot.Phase != portal.Off {
		return addonapi.PanelReasonPreempted
	}
	if n, up := panelNotifyCard(); up && keptOverHeld(n) && !slices.Contains(kept, addonapi.KeepNotify) {
		return addonapi.PanelReasonPreempted
	}
	return ""
}

// panelFrame checks an active panel lease at the start of a display frame: when something of the
// device's must take the screen, the panel is reclaimed so this very frame draws over it; otherwise
// true tells the display loop to leave the panel untouched.
func (d *Display) panelFrame(now time.Time, voicePhase string, boardBusy bool) bool {
	d.panelKeepFrame(now, voicePhase) // a dark screen lit for the home view (homeview_reverbox.go)
	h := addonHost()
	owner, taking := "", ""
	if h != nil {
		owner = h.PanelOwner()
		if owner == "" {
			taking = h.PanelTaking()
		}
	}
	if owner == "" {
		if taking != "" {
			var due []string
			if h.PanelTakingOffered(taking) {
				due = d.panelKeepDue(now, voicePhase)
				voicePhase, boardBusy = d.keptOut(now, voicePhase, boardBusy, due)
			}
			if reason := panelPreemptReason(now, voicePhase, boardBusy, due...); reason != "" {
				slog.Info("display: canceling in-flight panel handoff", "addon", taking, "reason", reason)
				h.ReleasePanel(taking, reason)
			}
			return true
		}
		if h != nil && h.PanelReleasing() {
			return true
		}
		d.addon.panel.mu.Lock()
		was := d.addon.panel.owner
		if was != "" {
			d.addon.panel.owner = ""
			d.addon.panel.uid = 0
			d.addon.panel.inputs = nil
			d.addon.panel.wakingDark = false
			d.addon.panel.videoSuspended = false
			d.addon.panel.paused = false
			d.handBack.Store(true)
			d.addon.panel.resetEdgeLocked()
			panelReclaim(d.dev)
		}
		d.addon.panel.mu.Unlock()
		if was != "" {
			d.pokeBTInputs()
		}
		d.panelKeepOffer(now)
		return false
	}
	isHome := h.PanelHome() == owner
	voicePhase, boardBusy, kept := d.panelKeep(isHome, now, owner, voicePhase, boardBusy)
	reason := panelPreemptReason(now, voicePhase, boardBusy, kept...)
	if reason == "" && isHome {
		reason = d.panelHomeReason(now, d.panelKeepNightReason(kept)...)
	}
	if reason != "" {
		slog.Info("display: reclaiming panel from add-on", "addon", owner, "reason", reason)
		d.panelQuiet(isHome)
		h.ReleasePanel(owner, reason)
		d.panelQuiet(false)
		return false
	}
	if isHome {
		d.panelHomeTicks(now, kept...)
		if !d.panelHomeDark(owner) {
			return false
		}
	} else if presence.Override() != presence.Nothing {
		// Somebody opened it, and it keeps the screen while it is used; then the screen goes out as it
		// does under any page.
		d.mu.Lock()
		on := d.on
		d.mu.Unlock()
		d.awayTick(now, on, keepawake.Held() || panelStreamActive(), false, nightNow(now))
	}
	if d.panelVideoSuspended() {
		// Add-on keeps its DRM panel lease while echod draws its hardware video. Preemption above
		// still ran first; only let the display loop paint while the stream is actually active so
		// we never flash TECHO5's clock/dashboard or trigger night-dark in the start/end windows.
		return !panelStreamActive()
	}
	return true
}

// panelPauser is the part of the add-on host that stops a home view drawing while the screen is out.
type panelPauser interface {
	PausePanel(id string, pause bool) bool
}

// Asked for by a type assertion, which fails without a word (panelKeeper).
var _ panelPauser = (*addonhost.Host)(nil)

// panelHomeDark keeps the home view's drawing with the screen: stopped while it is out, so that "off"
// costs what it says, and going again once it is lit. One that cannot be stopped gives the panel back,
// and is offered it again when the screen is lit; it reports false then.
func (d *Display) panelHomeDark(owner string) bool {
	d.mu.Lock()
	dark := !d.on
	d.mu.Unlock()
	p := &d.addon.panel
	p.mu.Lock()
	paused, streaming := p.paused, p.videoSuspended
	p.mu.Unlock()
	h := addonHost()
	pauser, ok := h.(panelPauser)
	if dark == paused || streaming || !ok {
		return true
	}
	if !pauser.PausePanel(owner, dark) && dark {
		slog.Info("display: the screen is out, taking the panel from the home view", "addon", owner)
		d.panelQuiet(true)
		// Not PanelReasonDevice, which would count as a person having put the view away.
		h.ReleasePanel(owner, addonapi.PanelReasonPreempted)
		d.panelQuiet(false)
		return false
	}
	p.mu.Lock()
	p.paused = dark
	p.mu.Unlock()
	return true
}

// panelQuiet has the release about to be made not count as a touch: a home view put away for the night
// or a notice leaves the room as untouched as it was.
func (d *Display) panelQuiet(on bool) {
	d.addon.panel.mu.Lock()
	d.addon.panel.quiet = on
	d.addon.panel.mu.Unlock()
}

// panelContact routes calibrated touchscreen contacts while an add-on owns the panel, intercepting a
// downward swipe from the top bezel (y0 <= 20, dy >= 72) on any finger as an unbreakable exit back to
// TECHO5.
func (d *Display) panelContact(c touch.Contact) {
	if c.ID < 0 || c.ID >= touch.MaxContacts {
		return
	}
	p := &d.addon.panel
	p.mu.Lock()
	if p.swallowing {
		if c.Phase == touch.ContactUp && p.wakingDark {
			p.wakingDark = false
			p.mu.Unlock()
			d.apply(true, d.ceilingOrDefault(), true)
			return
		}
		wake := false
		if c.Phase == touch.ContactCancel {
			p.fingers[c.ID] = panelFinger{}
			anyDown := false
			for i := range p.fingers {
				if p.fingers[i].down {
					anyDown = true
					break
				}
			}
			if !anyDown {
				p.swallowing = false
				p.wakingDark = false
				wake = true
			}
		}
		p.mu.Unlock()
		if wake {
			d.wake()
		}
		return
	}
	p.mu.Unlock()

	h := addonHost()
	if h == nil {
		return
	}
	owner := h.PanelOwner()
	if owner == "" {
		return
	}
	d.mu.Lock()
	on := d.on
	d.touchedAt = time.Now()
	d.mu.Unlock()

	p.emitMu.Lock()
	p.mu.Lock()
	if !on {
		p.resetEdgeLocked()
		if c.Phase == touch.ContactDown {
			p.wakingDark = true
			p.swallowing = true
		} else if c.Phase == touch.ContactCancel {
			p.wakingDark = false
			p.swallowing = false
		}
		p.mu.Unlock()
		p.emitMu.Unlock()
		return
	}

	id := c.ID
	pf := &p.fingers[id]
	if p.videoSuspended {
		// While full-screen hardware video is playing over a suspended panel lease, never forward
		// touches to the suspended compositor. Preserve top-edge swipe down as an unbreakable exit
		// and treat any tap as a request to hide the video and return to the add-on's UI.
		switch c.Phase {
		case touch.ContactDown:
			p.resetFingerEdgeLocked(id)
			p.edgeSeq++
			*pf = panelFinger{down: true, seq: p.edgeSeq, x0: c.X, y0: c.Y, lastX: c.X, lastY: c.Y, edgeActive: c.Y <= panelTopEdge}
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		case touch.ContactMove:
			if !pf.down {
				p.mu.Unlock()
				p.emitMu.Unlock()
				return
			}
			pf.lastX, pf.lastY = c.X, c.Y
			if pf.edgeActive {
				dx, dy := c.X-pf.x0, c.Y-pf.y0
				if dy >= panelSwipeExit && dy > iabs(dx) {
					p.resetEdgeLocked()
					p.swallowing = true
					p.mu.Unlock()
					p.emitMu.Unlock()
					slog.Info("display: panel lease ended by top-edge swipe during video stream", "addon", owner)
					d.panelSwipeOut(h, owner)
					return
				}
				if iabs(dx) > panelTapDrift || dy < -panelTapDrift {
					pf.edgeActive = false
				}
			}
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		case touch.ContactUp:
			if !pf.down {
				p.mu.Unlock()
				p.emitMu.Unlock()
				return
			}
			dx, dy := c.X-pf.x0, c.Y-pf.y0
			edge := pf.edgeActive
			p.resetFingerEdgeLocked(id)
			*pf = panelFinger{}
			if edge && dy >= panelSwipeExit && dy > iabs(dx) {
				p.resetEdgeLocked()
				p.swallowing = true
				p.mu.Unlock()
				p.emitMu.Unlock()
				slog.Info("display: panel lease ended by top-edge swipe during video stream", "addon", owner)
				d.panelSwipeOut(h, owner)
				return
			}
			isTap := iabs(dx) <= panelTapDrift && iabs(dy) <= panelTapDrift
			p.mu.Unlock()
			p.emitMu.Unlock()
			if isTap && !panelStreamControls() {
				panelVideoTap(h, owner)
			}
			return
		case touch.ContactCancel:
			p.resetFingerEdgeLocked(id)
			*pf = panelFinger{}
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		}
	}
	if c.Phase == touch.ContactDown {
		p.resetFingerEdgeLocked(id)
		p.edgeSeq++
		seq := p.edgeSeq
		*pf = panelFinger{down: true, seq: seq, x0: c.X, y0: c.Y, lastX: c.X, lastY: c.Y}
		if c.Y <= panelTopEdge {
			pf.edgeActive = true
			pf.edgeTimer = time.AfterFunc(panelEdgeHold, func() {
				p.emitMu.Lock()
				defer p.emitMu.Unlock()
				p.mu.Lock()
				f := &p.fingers[id]
				if p.owner != owner || !f.down || !f.edgeActive || f.seq != seq {
					p.mu.Unlock()
					return
				}
				x0, y0, lx, ly := f.x0, f.y0, f.lastX, f.lastY
				p.resetFingerEdgeLocked(id)
				f.forwarded = true
				p.mu.Unlock()
				cur := h.PanelOwner()
				if cur != owner || cur == "" {
					return
				}
				h.PanelTouch(cur, id, addonapi.PanelTouchDown, x0, y0)
				if lx != x0 || ly != y0 {
					h.PanelTouch(cur, id, addonapi.PanelTouchMove, lx, ly)
				}
			})
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		}
		pf.forwarded = true
		p.mu.Unlock()
		h.PanelTouch(owner, id, addonapi.PanelTouchDown, c.X, c.Y)
		p.emitMu.Unlock()
		return
	}

	if !pf.down {
		p.mu.Unlock()
		p.emitMu.Unlock()
		return
	}

	if pf.edgeActive {
		pf.lastX, pf.lastY = c.X, c.Y
		dx, dy := c.X-pf.x0, c.Y-pf.y0
		switch c.Phase {
		case touch.ContactMove:
			if dy >= panelSwipeExit && dy > iabs(dx) {
				p.resetEdgeLocked()
				p.swallowing = true
				p.mu.Unlock()
				p.emitMu.Unlock()
				slog.Info("display: panel lease ended by top-edge swipe", "addon", owner)
				d.panelSwipeOut(h, owner)
				return
			}
			if iabs(dx) > panelTapDrift || dy < -panelTapDrift {
				x0, y0 := pf.x0, pf.y0
				p.resetFingerEdgeLocked(id)
				pf.forwarded = true
				p.mu.Unlock()
				h.PanelTouch(owner, id, addonapi.PanelTouchDown, x0, y0)
				h.PanelTouch(owner, id, addonapi.PanelTouchMove, c.X, c.Y)
				p.emitMu.Unlock()
				return
			}
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		case touch.ContactUp:
			x0, y0 := pf.x0, pf.y0
			p.resetFingerEdgeLocked(id)
			*pf = panelFinger{}
			if dy >= panelSwipeExit && dy > iabs(dx) {
				p.resetEdgeLocked()
				p.swallowing = true
				p.mu.Unlock()
				p.emitMu.Unlock()
				slog.Info("display: panel lease ended by top-edge swipe", "addon", owner)
				d.panelSwipeOut(h, owner)
				return
			}
			p.mu.Unlock()
			h.PanelTouch(owner, id, addonapi.PanelTouchDown, x0, y0)
			if c.X != x0 || c.Y != y0 {
				h.PanelTouch(owner, id, addonapi.PanelTouchMove, c.X, c.Y)
			}
			h.PanelTouch(owner, id, addonapi.PanelTouchUp, c.X, c.Y)
			p.emitMu.Unlock()
			return
		case touch.ContactCancel:
			p.resetFingerEdgeLocked(id)
			*pf = panelFinger{}
			p.mu.Unlock()
			p.emitMu.Unlock()
			return
		}
	}

	forwarded := pf.forwarded
	if c.Phase == touch.ContactUp || c.Phase == touch.ContactCancel {
		*pf = panelFinger{}
	}
	p.mu.Unlock()
	if forwarded {
		h.PanelTouch(owner, id, string(c.Phase), c.X, c.Y)
	}
	p.emitMu.Unlock()
}

func iabs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
