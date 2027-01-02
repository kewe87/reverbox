//go:build reverbox

package serve

import (
	"log/slog"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view's compositor is stopped through its seat while the screen is out (Server.PausePanel). One
// that starts in that time, its browser having ended and been started again, is let in all the same: a
// compositor that finds its session inactive gives up after ten seconds (libseat), its add-on counts
// that as a crash, and after a few the screen is the device's own again when somebody comes to look. It
// is stopped like the one before once its page has been drawn (darkRest), or it has had time enough. So is
// one whose lease began on a dark screen, or whose screen went out while its page was still loading.

// seatDarkSettle is how long a compositor let in on a dark screen has before it is stopped; a variable
// for the tests.
var seatDarkSettle = addonapi.PanelDarkLoading

type seatDark struct {
	mu  sync.Mutex // one pause or wake at a time, so none is made on what has just changed
	out bool       // the screen is out; under seatServer.mu
}

// pauseForScreen stops the compositor for a screen that is out, and has it go on for one that is lit. One
// that is loading, or about to start, is stopped later.
func (ss *seatServer) pauseForScreen(pause, loading bool) error {
	ss.dark.mu.Lock()
	defer ss.dark.mu.Unlock()
	if !pause {
		ss.setScreenOut(false)
		return ss.Enable()
	}
	if loading {
		ss.setScreenOut(true)
		ss.darkAgainLater(nil)
		return nil
	}
	err := ss.Disable(seatDisableTimeout)
	if err == nil {
		ss.setScreenOut(true)
	}
	return err
}

func (ss *seatServer) setScreenOut(out bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.dark.out = out
}

// screenOut is whether the compositor is stopped, or waits to be, because the screen is out.
func (ss *seatServer) screenOut() bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.dark.out
}

// darkLetInLocked has a compositor that opens the seat on a dark screen start as on a lit one, and says
// whether it is to be stopped again. Under ss.mu.
func (ss *seatServer) darkLetInLocked() bool {
	if !ss.disabled || !ss.dark.out {
		return false
	}
	ss.disabled = false
	return true
}

// darkAgainLater stops the compositor c once it has settled, unless the screen is lit by then or c is
// gone; nil is whichever there is then.
func (ss *seatServer) darkAgainLater(c *seatClient) {
	time.AfterFunc(seatDarkSettle, func() { ss.darkStop(c) })
}

// darkRest stops the compositor on a dark screen now: its page is there.
func (ss *seatServer) darkRest() { ss.darkStop(nil) }

func (ss *seatServer) darkStop(c *seatClient) {
	ss.dark.mu.Lock()
	defer ss.dark.mu.Unlock()
	ss.mu.Lock()
	still := !ss.closed && ss.client != nil && (c == nil || ss.client == c) && ss.dark.out
	ss.mu.Unlock()
	if !still {
		return
	}
	if err := ss.Disable(seatDisableTimeout); err != nil {
		slog.Warn("seat: a compositor started on a dark screen could not be stopped", "addon", ss.addonID, "err", err)
	}
}
