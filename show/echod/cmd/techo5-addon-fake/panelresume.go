package main

import (
	"strings"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// resumeKeys is the keyboard's resume command (panelresume1): "resume cover [voice|preempted]" takes the
// panel back as a voice turn or a ring does, and "resume offer" offers it again as a free screen does.
func (d *fake) resumeKeys(rest string) {
	what, reason, _ := strings.Cut(strings.TrimSpace(rest), " ")
	switch what {
	case "cover":
		if reason == "" {
			reason = addonapi.PanelReasonVoice
		}
		if d.srv.PanelOwner() != d.id {
			d.say("the add-on does not have the panel")
			return
		}
		d.srv.ReleasePanel(d.id, reason)
		if d.srv.PanelKeptSeat() == d.id {
			d.say("took the panel back (%s), its seat kept; resume offer offers it again", reason)
		} else {
			d.say("took the panel back (%s); nothing is kept", reason)
		}
	case "offer":
		if d.srv.OfferResume(d.id) {
			d.say("sent panel.offer; the add-on has %s to answer with panel.take", addonapi.PanelOfferWindow)
		} else {
			d.say("not offered: no covered panel waits, or an offer is open")
		}
	default:
		d.say("resume takes cover [reason], or offer")
	}
}
