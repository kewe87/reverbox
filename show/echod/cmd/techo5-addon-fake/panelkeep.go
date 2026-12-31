package main

import (
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// homeviewActed counts the panel.acts, so that "homeview keep" does not put up again what one ended.
var homeviewActed atomic.Uint64

// PanelAct is the fake's serve.PanelActor: it says what a device would end, and puts what is left to the
// view.
func (d *fake) PanelAct(do string, shown []addonapi.KeptItem) error {
	ends := map[string][]string{
		addonapi.ActRingStop:      {addonapi.KeepTimer, addonapi.KeepAlarm},
		addonapi.ActRingSnooze:    {addonapi.KeepTimer, addonapi.KeepAlarm}, // a timer beside it stops
		addonapi.ActNotifyDismiss: {addonapi.KeepNotify},
		addonapi.ActVoiceStop:     {addonapi.KeepVoice},
	}[do]
	left := slices.DeleteFunc(slices.Clone(shown), func(it addonapi.KeptItem) bool { return slices.Contains(ends, it.What) })
	homeviewActed.Add(1)
	d.say("panel.act %s: the device does it", do)
	d.srv.PanelKeep(d.id, left)
	return nil
}

// homeviewKeep is the keyboard's "homeview keep": what is up, some of addon.json's "keeps" with commas, or
// nothing. As a device with Home view keeps the screen on, it puts that to the home view, and takes the
// panel back for what the view did not claim or did not confirm in time.
func (d *fake) homeviewKeep(rest string) {
	if d.srv.PanelHome() == "" {
		d.say("the add-on does not have the panel as the home screen: homeview on, and have it take the panel")
		return
	}
	back := func(what, why string) {
		reason := addonapi.PanelReasonPreempted
		if what == addonapi.KeepVoice {
			reason = addonapi.PanelReasonVoice
		}
		d.srv.ReleasePanel(d.id, reason)
		d.say("%s: the device takes the panel back and draws it itself", why)
	}
	claims := d.srv.PanelClaims(d.id)
	var show []addonapi.KeptItem
	for _, what := range strings.Split(rest, ",") {
		if what = strings.TrimSpace(what); what == "" {
			continue
		}
		if !slices.Contains(claims, what) {
			back(what, "panel.take did not claim "+what)
			return
		}
		show = append(show, sampleKept(what))
	}
	if !d.srv.PanelKeep(d.id, show) {
		if len(show) > 0 {
			back(show[0].What, "it did not confirm an earlier panel.keep")
			return
		}
		d.say("nothing is up")
		return
	}
	d.say("sent panel.keep; the add-on has %s to answer with panel.kept", addonapi.PanelKeepWithin)
	acted := homeviewActed.Load()
	time.AfterFunc(addonapi.PanelKeepWithin+100*time.Millisecond, func() {
		if homeviewActed.Load() != acted {
			return // it answered: panel.act needs that
		}
		if d.srv.PanelKeep(d.id, show) {
			d.say("it confirmed: the view keeps the screen")
			return
		}
		back(show[0].What, "no panel.kept in time")
	})
}

// sampleKept is something of each kind for the add-on to draw.
func sampleKept(what string) addonapi.KeptItem {
	it := addonapi.KeptItem{What: what}
	switch what {
	case addonapi.KeepTimer:
		it.Label = "Pasta"
	case addonapi.KeepAlarm:
		it.Label = "Wake up"
	case addonapi.KeepNotify:
		it.Title, it.Message, it.Icon = "Washing machine", "The washing is done.", "mdi:washing-machine"
	case addonapi.KeepAnnounce:
		it.From, it.Message = "Kitchen", "Dinner is ready."
	case addonapi.KeepDoorbell:
		it.Camera = "camera.front_door"
	}
	return it
}
