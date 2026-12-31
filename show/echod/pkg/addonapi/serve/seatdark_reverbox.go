//go:build reverbox

package serve

import (
	"log/slog"
	"sync"
	"time"
)

// A home view's compositor is stopped through its seat while the screen is out (Server.PausePanel). One
// that starts in that time, its browser having ended and been started again, is let in all the same: a
// compositor that finds its session inactive gives up after ten seconds (libseat), its add-on counts
// that as a crash, and after a few the screen is the device's own again when somebody comes to look. It
// is stopped like the one before once it has had time to open the display.

// seatDarkSettle is how long a compositor let in on a dark screen has before it is stopped; a variable
// for the tests.
var seatDarkSettle = 10 * time.Second

type seatDark struct {
	mu  sync.Mutex // one pause or wake at a time, so none is made on what has just changed
	out bool       // the screen is out; under seatServer.mu
}

// pauseForScreen stops the compositor for a screen that is out, and has it go on for one that is lit.
func (ss *seatServer) pauseForScreen(pause bool) error {
	ss.dark.mu.Lock()
	defer ss.dark.mu.Unlock()
	if !pause {
		ss.setScreenOut(false)
		return ss.Enable()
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
// gone.
func (ss *seatServer) darkAgainLater(c *seatClient) {
	time.AfterFunc(seatDarkSettle, func() {
		ss.dark.mu.Lock()
		defer ss.dark.mu.Unlock()
		ss.mu.Lock()
		still := !ss.closed && ss.client == c && ss.dark.out
		ss.mu.Unlock()
		if !still {
			return
		}
		if err := ss.Disable(seatDisableTimeout); err != nil {
			slog.Warn("seat: a compositor started on a dark screen could not be stopped", "addon", ss.addonID, "err", err)
		}
	})
}
