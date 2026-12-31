package addonhost

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// While the screen is out a home view that holds no display is not taken back; once it is lit it is.
func TestPanelHomeNotStalledOnADarkScreen(t *testing.T) {
	r, c, ch := panelHomeRig(t)
	takeOffered(t, r, c, ch)
	t.Cleanup(func() { r.h.ReleasePanel("", addonapi.PanelReasonDevice) })
	var dark atomic.Bool
	dark.Store(true)
	b := &panelBridge{host: r.h, disp: &shownPanel{}, grace: 20 * time.Millisecond, poll: 20 * time.Millisecond,
		drawnBy: func(uint32) bool { return false }, dark: func(string) bool { return dark.Load() }}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { defer close(done); b.watchStall("meals", r.g.UID, stop) }()
	t.Cleanup(func() { close(stop); <-done })
	time.Sleep(200 * time.Millisecond)
	if r.h.PanelOwner() != "meals" {
		t.Fatal("taken back on a dark screen")
	}
	dark.Store(false)
	if ev := panelNext(t, ch); ev.State.Active || ev.State.Reason != addonapi.PanelReasonStalled {
		t.Fatalf("%+v", ev)
	}
}
