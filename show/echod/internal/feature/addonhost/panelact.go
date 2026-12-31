package addonhost

import (
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

var _ serve.PanelActor = (*device)(nil)

// What panel.act reaches, each the way the device's own screen and buttons end it; variables so that a
// test can set them.
var (
	actTimerRinging = func() (string, bool) { return timer.Get().RingingName() }
	actAlarmRinging = func() *alarm.Ring { return alarm.Get().View(time.Now()).Ringing }
	actRingStop     = ring.End    // Stop on the ringing page
	actRingSnooze   = ring.Accept // Snooze there
	actCard         = func() (notify.Notification, bool) { return notify.Get().Card() }
	actCardTap      = func(id string) bool { return notify.Get().Tap(id) }
	actVoiceBusy    = func() bool { return voice.Get().Busy() }
	actVoiceStop    = func() { voice.Get().Cancel() } // the tap that ends listening
)

// PanelAct ends something a home view shows (serve.PanelActor). shown is what the view was asked to show;
// what is up now is looked at again, so that nothing that came up since is ended unseen.
func (d *device) PanelAct(do string, shown []addonapi.KeptItem) error {
	gone := func(why string) error { return addonapi.Errorf(addonapi.CodeNotFound, "%s", why) }
	switch do {
	case addonapi.ActRingStop, addonapi.ActRingSnooze:
		name, timing := actTimerRinging()
		al := actAlarmRinging()
		switch {
		case !timing && al == nil:
			return gone("nothing is ringing")
		case do == addonapi.ActRingSnooze && al == nil:
			return gone("there is no alarm to snooze")
		case timing && !slices.Contains(shown, addonapi.KeptItem{What: addonapi.KeepTimer, Label: name}),
			al != nil && !slices.Contains(shown, addonapi.KeptItem{What: addonapi.KeepAlarm, Label: al.Label}):
			return gone("something rings that the view was not asked to show")
		}
		if do == addonapi.ActRingSnooze {
			actRingSnooze()
		} else {
			actRingStop()
		}
	case addonapi.ActNotifyDismiss:
		n, up := actCard()
		same := up && !n.Own && !n.Critical && len(n.Buttons) == 0 &&
			slices.Contains(shown, addonapi.KeptItem{What: addonapi.KeepNotify, Title: n.Title, Message: n.Message, Icon: n.Icon})
		if !same || !actCardTap(n.ID) {
			return gone("that notification is not up any more")
		}
	case addonapi.ActVoiceStop:
		if !actVoiceBusy() {
			return gone("no voice turn is running")
		}
		actVoiceStop()
	}
	return nil
}
