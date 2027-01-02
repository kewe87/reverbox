package addonapi

import (
	"context"
	"time"
)

// A home view that is there at once (paneldark1). The device offers the panel (panel.offer) on a dark
// screen too, so that the view's page is loaded before anybody looks: after a start, an update, or the
// view's process ending. The screen stays dark for it. While the screen is out the view has nothing to
// draw and nothing to reckon: the device says so with panel.dark, having stopped the view's compositor
// through its seat, and says so again once the screen is lit. The view says with panel.drawn when its page
// is on its display, the first time and each time after panel.dark {"dark":false}: the device lights the
// panel then, rather than over the picture of before, for no longer than PanelDrawnWithin.
//
// On a dark screen the compositor runs until the page has been drawn once, or PanelDarkLoading is over:
// panel.drawn is answered once it is stopped, and everything the view runs may stand still from then on.
// Before panel.drawn has been said, a view asked to show a voice turn (panel.keep) has PanelReadyWithin to
// answer, and the device shows nothing of its own meanwhile.

// LevelPanelDark1 is panel.dark, panel.drawn, and the panel offered on a dark screen.
const LevelPanelDark1 = "paneldark1"

const (
	// EventPanelDark tells the add-on that has the panel as the home screen that the screen went out, or is
	// lit again (PanelDark).
	EventPanelDark = "panel.dark"
	// OpPanelDrawn is that add-on saying its page is on the display now. It needs panel.home.
	OpPanelDrawn = "panel.drawn"
)

const (
	// PanelDrawnWithin is how long a screen that is lit waits, dark, for the view's picture.
	PanelDrawnWithin = time.Second
	// PanelDarkLoading is how long a compositor runs on a dark screen whose page says nothing.
	PanelDarkLoading = 45 * time.Second
	// PanelReadyWithin is how long the device waits for a home view that is still loading, before it shows
	// a voice turn itself: a browser on the slowest screens takes 10 to 25 seconds from nothing to a page.
	PanelReadyWithin = 30 * time.Second
)

// PanelDark is panel.dark.
type PanelDark struct {
	Dark bool `json:"dark"`
}

// PanelDrawn says that the home view's page is on the display. On a dark screen it returns once the
// compositor is stopped.
func (c *Client) PanelDrawn(ctx context.Context) error {
	return c.Call(ctx, OpPanelDrawn, None{}, nil)
}
