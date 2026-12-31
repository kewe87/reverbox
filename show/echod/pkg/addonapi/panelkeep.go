package addonapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// A home view that keeps the screen (panelkeep1). Without it, whatever the device has to show takes the
// panel back from a home view (panelhome.go). An add-on with panel.keep names in addon.json's "keeps",
// and at each panel.take, what it shows itself. Where the owner allows it (Home view keeps the screen),
// the device then does not take the panel back for those: it sends panel.keep with what is up, and the
// add-on answers panel.kept within PanelKeepWithin to say it shows it. Without that answer the device
// takes the panel back and draws it, as ever. Only the night asked right after a take has longer, and is
// asked again meanwhile, as the view's page may still be loading. Sounds are the device's either way: a ring is heard, and
// ended with the buttons or by voice, whatever is drawn. Setup, the hotspot, Wi-Fi, the PIN, consents,
// questions asked at the device, calls, updates and critical notifications are never an add-on's.

// LevelPanelKeep1 is a home view keeping the screen (panel.keep).
const LevelPanelKeep1 = "panelkeep1"

// CapPanelKeep ("panelkeep1") lets the add-on, as the home screen, show what would otherwise take the
// screen from it. It needs CapPanelHome.
const CapPanelKeep = "panel.keep"

const (
	// EventPanelKeep is what the home view is to show in the device's place: all of it, each time it
	// changes, and again every PanelKeepAskAgain while there is something.
	EventPanelKeep = "panel.keep"
	// OpPanelKept is the add-on's answer: it shows what the panel.keep with that seq named.
	OpPanelKept = "panel.kept"
	// OpPanelAct ends something of what the view shows, as a tap or a button on the device does
	// (PanelAct).
	OpPanelAct = "panel.act"
)

// What panel.act does (PanelAct.Do), and what of the confirmed show each needs.
const (
	ActRingStop      = "ring.stop"      // timer or alarm: ends what rings
	ActRingSnooze    = "ring.snooze"    // alarm: puts it off; a timer beside it cannot be put off and stops
	ActNotifyDismiss = "notify.dismiss" // notify
	ActVoiceStop     = "voice.stop"     // voice: ends the turn that is running
)

const (
	// PanelKeepWithin is how long the add-on has to answer a panel.keep that names something.
	PanelKeepWithin = time.Second
	// PanelKeepAskAgain is how often the device asks again while there is something, so that a view that
	// hangs is found out.
	PanelKeepAskAgain = 5 * time.Second
)

// What a home view may keep the screen over.
const (
	KeepVoice    = "voice"    // a voice turn; its phases are voice events, so it needs voice.events
	KeepTimer    = "timer"    // a ringing timer
	KeepAlarm    = "alarm"    // a ringing alarm
	KeepNotify   = "notify"   // a notification without buttons that is not critical
	KeepAnnounce = "announce" // an announcement
	KeepDoorbell = "doorbell" // the doorbell
	KeepNight    = "night"    // the night, where the device would show a night light or clock
)

// Keeps is every value of addon.json's "keeps".
var Keeps = []string{KeepVoice, KeepTimer, KeepAlarm, KeepNotify, KeepAnnounce, KeepDoorbell, KeepNight}

// KeptItem is one thing a panel.keep asks the add-on to show. What is one of Keeps; the rest is filled
// where it applies and the add-on has no other event for it.
type KeptItem struct {
	What    string `json:"what"`
	Label   string `json:"label,omitempty"`   // timer, alarm
	Title   string `json:"title,omitempty"`   // notify
	Message string `json:"message,omitempty"` // notify, announce
	Icon    string `json:"icon,omitempty"`    // notify: an mdi icon
	From    string `json:"from,omitempty"`    // announce
	Camera  string `json:"camera,omitempty"`  // doorbell: the camera entity
}

// PanelKeep is a panel.keep event's data. An empty Show says that nothing is up any more; it is not
// answered and has no WithinMs.
type PanelKeep struct {
	Seq      uint64     `json:"seq"`
	WithinMs int        `json:"within_ms,omitempty"`
	Show     []KeptItem `json:"show"`
}

// PanelKept is the arguments of panel.kept.
type PanelKept struct {
	Seq uint64 `json:"seq"`
}

// PanelAct is the arguments of panel.act: the seq of the panel.keep the add-on has confirmed, and what to
// do, one of the Act values.
type PanelAct struct {
	Seq uint64 `json:"seq"`
	Do  string `json:"do"`
}

// PanelTake is the arguments of panel.take.
type PanelTake struct {
	// Keeps is what this view shows itself as the home screen, some of addon.json's "keeps". A device
	// before panelkeep1 refuses the argument (bad_request).
	Keeps []string `json:"keeps,omitempty"`
	// Resume asks for the panel to come back after what covers it (panelresume.go).
	Resume bool `json:"resume,omitempty"`
}

// ValidKeeps checks addon.json's "keeps" against the add-on's capabilities.
func ValidKeeps(caps, keeps []string) error {
	has := slices.Contains(caps, CapPanelKeep)
	switch {
	case has && len(keeps) == 0:
		return fmt.Errorf(`the %s capability needs "keeps", what it shows itself`, CapPanelKeep)
	case !has && len(keeps) > 0:
		return fmt.Errorf(`"keeps" is for an add-on with the %s capability`, CapPanelKeep)
	}
	for i, k := range keeps {
		switch {
		case !slices.Contains(Keeps, k):
			return fmt.Errorf(`"keeps" names %q, which is not one of %v`, k, Keeps)
		case slices.Contains(keeps[:i], k):
			return errors.New(`"keeps" names one of them twice`)
		case k == KeepVoice && !slices.Contains(caps, CapVoiceEvents):
			return fmt.Errorf(`"keeps" names %q, which needs %s`, k, CapVoiceEvents)
		}
	}
	return nil
}

// PanelTakeKeeping is PanelTake for a home view that shows keeps itself (panel.keep).
func (c *Client) PanelTakeKeeping(ctx context.Context, keeps ...string) (PanelLease, error) {
	var out PanelLease
	err := c.Call(ctx, OpPanelTake, PanelTake{Keeps: keeps}, &out)
	return out, err
}

// PanelKept answers the panel.keep numbered seq: the add-on shows what it named. The panel.keep event
// arrives on Events (Event.Decode into PanelKeep).
func (c *Client) PanelKept(ctx context.Context, seq uint64) error {
	return c.Call(ctx, OpPanelKept, PanelKept{Seq: seq}, nil)
}

// PanelAct ends something of what the panel.keep numbered seq named, which the add-on has confirmed with
// PanelKept. It is refused for anything that is not up and shown by the view.
func (c *Client) PanelAct(ctx context.Context, seq uint64, do string) error {
	return c.Call(ctx, OpPanelAct, PanelAct{Seq: seq, Do: do}, nil)
}
