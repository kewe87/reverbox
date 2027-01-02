package addonapi

import "context"

// A panel that comes back (panelresume1). Something of the device's takes the panel for a while, a voice
// turn, a ringing timer or alarm, an announcement, the doorbell or a call, and then the add-on's page is
// over. With "resume" in panel.take, the device keeps the compositor's seat instead, stopped, says so
// with "resume" in panel.state, and offers the panel again (panel.offer) once the screen is free. The
// add-on pauses what it plays meanwhile and keeps its compositor, and takes the panel again within the
// offer's window: the same seat_socket, and a new audio.sock. It asks with panelresume1 in its
// catalog entry's "requires".
//
// The home view (panelhome.go) comes back from what a person puts over it and from the night too, by the
// offers it gets as that. One that is not to come back after all is told so with a second panel.state,
// without "resume".

// LevelPanelResume1 is a panel that comes back after what covered it.
const LevelPanelResume1 = "panelresume1"

// PanelTakeResumable is PanelTake for a panel that is to come back after what covers it. A device before
// panelresume1 refuses the argument (bad_request).
func (c *Client) PanelTakeResumable(ctx context.Context) (PanelLease, error) {
	var out PanelLease
	err := c.Call(ctx, OpPanelTake, PanelTake{Resume: true}, &out)
	return out, err
}
