package addonhost

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/buttons"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// shownPanel is a fakePanelDisplay with no video over the panel.
type shownPanel struct{ fakePanelDisplay }

func (*shownPanel) PanelVideoSuspendedFor(string) bool { return false }

// panelHomeRig is an add-on granted panel.home, connected, on a device with a panel.
func panelHomeRig(t *testing.T) (*hostRig, *addonapi.Client, <-chan addonapi.PanelEvent) {
	t.Helper()
	skipWithoutAddons(t)
	if !hasScreen() {
		t.Skip("no screen on this build")
	}
	oldProc := panelProcDir
	t.Cleanup(func() { panelProcDir = oldProc })
	panelProcDir = t.TempDir()

	r := newHostRig(t)
	r.g.UID = 30001
	r.h.srv.PeerUID = func(net.Conn) (uint32, error) { return 30001, nil }
	caps := []string{addonapi.CapScreen, addonapi.CapPanel, addonapi.CapPanelHome}
	r.g.Man.Capabilities = append(r.g.Man.Capabilities, caps...)
	r.g.Agreed.Capabilities = append(r.g.Agreed.Capabilities, caps...)
	r.h.SetScreen(&display{})
	r.h.SetPanel(&shownPanel{})
	path, err := r.h.Open(r.g)
	if err != nil {
		t.Fatal(err)
	}
	c, err := addonapi.Dial(sctx(t), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return r, c, c.WatchPanel()
}

func panelNext(t *testing.T, ch <-chan addonapi.PanelEvent) addonapi.PanelEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no panel event")
	}
	return addonapi.PanelEvent{}
}

func takeOffered(t *testing.T, r *hostRig, c *addonapi.Client, ch <-chan addonapi.PanelEvent) {
	t.Helper()
	r.h.SetPanelHome("meals")
	if !r.h.OfferPanel("meals", false) {
		t.Fatal("no offer")
	}
	if ev := panelNext(t, ch); ev.Event != addonapi.EventPanelOffer {
		t.Fatalf("%+v", ev)
	}
	if _, err := c.PanelTake(sctx(t)); err != nil {
		t.Fatal(err)
	}
	if ev := panelNext(t, ch); !ev.State.Active {
		t.Fatalf("%+v", ev)
	}
}

// A tap on the Action button stays the voice button's while a home view is up, and is Back for the same
// add-on once it is not the home screen's.
func TestPanelHomeLeavesTheActionButton(t *testing.T) {
	r, c, ch := panelHomeRig(t)
	takeOffered(t, r, c, ch)
	tap := buttons.Event{Name: buttons.Action, Kind: buttons.Tap}
	if r.h.actionClaimed(tap) {
		t.Fatal("the tap was claimed for a home view")
	}
	r.h.buttonEvent(tap)
	r.h.SetPanelHome("")
	// The tap sent nothing: what comes next is the end of the lease.
	if ev := panelNext(t, ch); ev.Event != addonapi.EventPanelState || ev.State.Reason != addonapi.PanelReasonUnchosen {
		t.Fatalf("%+v", ev)
	}
	r.h.Asked("meals")
	if _, err := c.PanelTake(sctx(t)); err != nil {
		t.Fatal(err)
	}
	panelNext(t, ch)
	if !r.h.actionClaimed(tap) {
		t.Error("the tap was not claimed for a panel opened by hand")
	}
}

// askingPanel runs during while a take is still on its way.
type askingPanel struct {
	shownPanel
	during func()
}

func (p *askingPanel) TakePanel(id string, uid uint32) (addonapi.PanelLease, error) {
	p.during()
	return p.shownPanel.TakePanel(id, uid)
}

// Longer listening is barred by an add-on that draws the whole screen (screenTaken), and not by the home view, neither
// while it takes the panel on an offer nor once it has it. The same add-on opened by hand does bar it.
func TestPanelHomeDoesNotCountAsTheScreenTaken(t *testing.T) {
	r, c, ch := panelHomeRig(t)
	var during []bool
	r.h.SetPanel(&askingPanel{during: func() { during = append(during, r.h.screenTaken()) }})
	takeOffered(t, r, c, ch)
	if r.h.screenTaken() {
		t.Error("the home view counts as the screen taken")
	}
	r.h.SetPanelHome("")
	panelNext(t, ch) // the end of the lease
	r.h.Asked("meals")
	// The release tells the view before it is through: a take that comes meanwhile is told busy.
	until := time.Now().Add(5 * time.Second)
	for _, err := c.PanelTake(sctx(t)); err != nil; _, err = c.PanelTake(sctx(t)) {
		if time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	panelNext(t, ch)
	if !r.h.screenTaken() {
		t.Error("a panel opened by hand does not count as the screen taken")
	}
	if !slices.Equal(during, []bool{false, true}) {
		t.Errorf("midway through the offered take and the one by hand: %v, want [false true]", during)
	}
}

// A home view that has the panel and draws nothing gives it back, one that draws keeps it, and so does
// one opened by hand, which has somebody there.
func TestPanelHomeStalledGivesThePanelBack(t *testing.T) {
	oldGrace, oldPoll, oldDrawn := panelStallGrace, panelStallPoll, panelDrawnBy
	t.Cleanup(func() { panelStallGrace, panelStallPoll, panelDrawnBy = oldGrace, oldPoll, oldDrawn })
	panelStallGrace, panelStallPoll = 20*time.Millisecond, 20*time.Millisecond
	var drawn atomic.Bool
	panelDrawnBy = func(uint32) bool { return drawn.Load() }

	r, c, ch := panelHomeRig(t)
	t.Cleanup(func() { r.h.ReleasePanel("", addonapi.PanelReasonDevice) }) // ends the watch before its variables are put back
	drawn.Store(true)
	takeOffered(t, r, c, ch)
	time.Sleep(200 * time.Millisecond)
	if r.h.PanelOwner() != "meals" {
		t.Fatal("a view that draws lost the panel")
	}
	drawn.Store(false)
	if ev := panelNext(t, ch); ev.State.Active || ev.State.Reason != addonapi.PanelReasonStalled {
		t.Fatalf("%+v", ev)
	}

	r.h.SetPanelHome("")
	r.h.Asked("meals")
	// The release tells the view before it is through: a take that comes meanwhile is told busy.
	until := time.Now().Add(5 * time.Second)
	for _, err := c.PanelTake(sctx(t)); err != nil; _, err = c.PanelTake(sctx(t)) {
		if time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if r.h.PanelOwner() != "meals" {
		t.Error("a panel opened by hand was taken back for not drawing")
	}
}

// Only a DRM card or a framebuffer is a display: an add-on with a render or an input node alone draws
// nothing anybody sees.
func TestDisplayHeldBy(t *testing.T) {
	oldProc := panelProcDir
	t.Cleanup(func() { panelProcDir = oldProc })
	panelProcDir = t.TempDir()
	proc := func(pid int, uid uint32, target, maps string) {
		dir := filepath.Join(panelProcDir, fmt.Sprint(pid))
		if err := os.MkdirAll(filepath.Join(dir, "fd"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "status"), fmt.Appendf(nil, "Uid:\t%d\t%d\t%d\t%d\n", uid, uid, uid, uid), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "maps"), []byte(maps), 0o644)
		if err := os.Symlink(target, filepath.Join(dir, "fd", "3")); err != nil {
			t.Fatal(err)
		}
	}
	proc(101, 30005, "/dev/dri/renderD128", "")
	proc(102, 30005, "/dev/input/event2", "")
	proc(103, 30006, "/dev/dri/card0", "")
	proc(104, 30007, "/dev/null", "7f000000-7f400000 rw-s 00000000 00:05 42 /dev/fb0\n")
	for uid, want := range map[uint32]bool{30005: false, 30006: true, 30007: true, 30008: false} {
		if got := displayHeldBy(uid); got != want {
			t.Errorf("displayHeldBy(%d) = %v, want %v", uid, got, want)
		}
	}
}

// Clock style offers an add-on with panel.home, marked as running its own display, and none with panel
// alone.
func TestPanelHomeIsAChoiceOfClockStyle(t *testing.T) {
	r := newHostRig(t)
	grant := func(caps ...string) {
		m := mealsManifest()
		m.Capabilities = append(slices.Clone(m.Capabilities), caps...)
		r.g.Man, r.g.Agreed.Capabilities = m, m.Capabilities
	}
	grant(addonapi.CapScreen, addonapi.CapPanel)
	if got := r.h.FaceAddons(); len(got) != 0 {
		t.Errorf("with panel alone: %+v", got)
	}
	grant(addonapi.CapScreen, addonapi.CapPanel, addonapi.CapPanelHome)
	if got := r.h.FaceAddons(); !slices.Equal(got, []FaceAddon{{ID: "meals", Name: "Meals", Panel: true}}) {
		t.Errorf("with panel.home: %+v", got)
	}
}
