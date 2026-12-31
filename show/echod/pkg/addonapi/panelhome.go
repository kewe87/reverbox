package addonapi

import (
	"slices"
	"time"
)

// Listed from here rather than in the list itself, so that list is left as it is.
func init() {
	Capabilities = slices.Insert(Capabilities, slices.Index(Capabilities, CapPanel)+1, CapPanelHome, CapPanelKeep, CapPanelAwake)
}

// Home views (panelhome1): an add-on with the panel.home capability can be chosen on the Clock style
// select as a home face is (face.go), and is then offered the panel whenever the clock would have the
// screen to itself. The owner's choice stands in for the tap panel.take otherwise answers: a panel.offer
// allows one panel.take within PanelOfferWindow, and nothing else does without a person. Everything the
// device has to show takes the panel back, and a new offer follows once that is over.

// LevelPanelHome1 is an add-on's own display as the home screen (panel.home).
const LevelPanelHome1 = "panelhome1"

// CapPanelHome ("panelhome1") lets the owner choose the add-on's own display as the home screen instead
// of the clock. It needs CapPanel.
const CapPanelHome = "panel.home"

// EventPanelOffer is the device offering the panel to the add-on chosen as the home screen.
const EventPanelOffer = "panel.offer"

// PanelOfferWindow is how long after a panel.offer a panel.take answers it.
const PanelOfferWindow = 10 * time.Second

// PanelState.Reason values of a home view, beside those of every panel: the night has the screen, the
// owner chose something else for the home screen, and the add-on had the panel without drawing on it.
const (
	PanelReasonNight    = "night"
	PanelReasonUnchosen = "unchosen"
	PanelReasonStalled  = "stalled"
)

// PanelOffer is panel.offer: how long the add-on has to answer it with panel.take.
type PanelOffer struct {
	WithinMs int `json:"within_ms"`
}
