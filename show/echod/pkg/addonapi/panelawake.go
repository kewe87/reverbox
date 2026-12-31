package addonapi

import (
	"context"
	"time"
)

// A home view that keeps the screen awake (panelawake1): a page somebody reads without touching it, a
// recipe while cooking. While the home view, with the panel, says so with panel.awake, the screen is not
// dimmed after idle and does not go out because nobody is near. The Sleep sensor, nobody home, the night
// and switching the screen off come first, and it holds no longer than PanelAwakeUntouched past the last
// touch. Say it again every minute: unsaid for PanelAwakeFor it lapses, and it is over with the panel.

// LevelPanelAwake1 is a home view keeping the screen awake (panel.awake).
const LevelPanelAwake1 = "panelawake1"

// CapPanelAwake ("panelawake1") lets the add-on, as the home screen, keep the screen awake while its
// page asks. It needs CapPanelHome.
const CapPanelAwake = "panel.awake"

// OpPanelAwake asks for the screen to stay awake, or gives that up (PanelAwake).
const OpPanelAwake = "panel.awake"

const (
	// PanelAwakeFor is how long one panel.awake holds.
	PanelAwakeFor = 150 * time.Second
	// PanelAwakeUntouched is how long past the last touch the screen is held, whatever is asked.
	PanelAwakeUntouched = 3 * time.Hour
)

// PanelAwake is the arguments of panel.awake.
type PanelAwake struct {
	On bool `json:"on"`
}

// PanelAwake keeps the screen awake for PanelAwakeFor, or with on false gives that up. Only the home
// view that has the panel may ask.
func (c *Client) PanelAwake(ctx context.Context, on bool) error {
	return c.Call(ctx, OpPanelAwake, PanelAwake{On: on}, nil)
}
