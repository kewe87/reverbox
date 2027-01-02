//go:build !reverbox

package serve

// Letting a compositor in on a dark screen is the Reverbox edition's (seatdark_reverbox.go).

type seatDark struct{}

func (ss *seatServer) pauseForScreen(pause, _ bool) error {
	if pause {
		return ss.Disable(seatDisableTimeout)
	}
	return ss.Enable()
}

func (ss *seatServer) screenOut() bool { return false }

func (ss *seatServer) darkLetInLocked() bool { return false }

func (ss *seatServer) darkAgainLater(*seatClient) {}

func (ss *seatServer) darkRest() {}
