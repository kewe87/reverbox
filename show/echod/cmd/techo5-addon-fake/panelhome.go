package main

import (
	"slices"
	"strings"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// homeviewEnds is why a device takes the panel back from a home view, as the homeview command says it.
var homeviewEnds = []string{addonapi.PanelReasonVoice, addonapi.PanelReasonPreempted, addonapi.PanelReasonNight,
	addonapi.PanelReasonGesture, addonapi.PanelReasonButtons, addonapi.PanelReasonDevice, addonapi.PanelReasonStalled}

// homeviewKeys is the keyboard's homeview command: chooses the add-on as the home screen (panel.home) and
// offers it the panel, takes the panel back as a device does, and offers it again. A device makes the
// offers itself; here each is asked for, and one a device would hold back is said to be.
func (d *fake) homeviewKeys(rest string) {
	if d.family == "dot" {
		d.say("a dot has no screen")
		return
	}
	g, _ := d.srv.Grant(d.id)
	if !g.Has(addonapi.CapPanelHome) {
		d.say("the manifest does not grant %s", addonapi.CapPanelHome)
		return
	}
	offer := func() {
		if d.srv.OfferPanel(d.id, true) {
			d.say("sent panel.offer; the add-on has %s to answer with panel.take", addonapi.PanelOfferWindow)
			return
		}
		d.say("not offered: it is not chosen or not connected, it has the panel or an offer, or the last ones came to nothing")
	}
	switch what := strings.TrimSpace(rest); {
	case what == "on":
		d.srv.SetPanelHome(d.id)
		d.say("chosen as the home screen")
		offer()
	case what == "off":
		d.srv.SetPanelHome("")
		d.say("no longer the home screen")
	case what == "offer":
		offer()
	case what == "awake":
		if d.srv.PanelAwake() {
			d.say("awake: the view keeps the screen from dimming and going off (panel.awake)")
		} else {
			d.say("not awake: the screen dims and goes off as usual")
		}
	case what == "dark" && d.srv.PanelHome() == "":
		if d.srv.OfferPanelDark(d.id) {
			d.say("the screen is out; sent panel.offer. Once the add-on has the panel, homeview dark tells it of the screen")
		} else {
			d.say("the screen is out; not offered: the add-on is not chosen, or the last ones came to nothing")
		}
	case what == "dark", what == "light":
		if d.srv.PausePanel(d.id, what == "dark") {
			d.say("the screen is %s (panel.dark)", map[string]string{"dark": "out", "light": "lit"}[what])
		} else {
			d.say("the view's compositor could not be stopped or woken; a device would take the panel back")
		}
	case what == "drawn":
		if d.srv.PanelDrawn(d.id) {
			d.say("drawn: nothing to wait for before the screen is lit")
		} else {
			d.say("not drawn yet since the screen was lit")
		}
	case what == "keep" || strings.HasPrefix(what, "keep "):
		d.homeviewKeep(strings.TrimPrefix(what, "keep"))
	case slices.Contains(homeviewEnds, what):
		if d.srv.PanelHome() == "" {
			d.say("the add-on does not have the panel as the home screen")
			return
		}
		d.srv.ReleasePanel(d.id, what)
		d.say("took the panel back (%s); homeview offer offers it again", what)
	default:
		d.say("homeview takes on, off, offer, keep, awake, dark, light, drawn, or what takes the panel back: %s", strings.Join(homeviewEnds, ", "))
	}
}
