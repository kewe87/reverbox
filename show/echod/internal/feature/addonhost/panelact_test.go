package addonhost

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// actSeams puts everything panel.act reaches in the test's hands, and answers what was done.
func actSeams(t *testing.T) *[]string {
	t.Helper()
	oldTimer, oldAlarm, oldStop, oldSnooze := actTimerRinging, actAlarmRinging, actRingStop, actRingSnooze
	oldCard, oldTap, oldBusy, oldVoice := actCard, actCardTap, actVoiceBusy, actVoiceStop
	t.Cleanup(func() {
		actTimerRinging, actAlarmRinging, actRingStop, actRingSnooze = oldTimer, oldAlarm, oldStop, oldSnooze
		actCard, actCardTap, actVoiceBusy, actVoiceStop = oldCard, oldTap, oldBusy, oldVoice
	})
	did := &[]string{}
	actTimerRinging = func() (string, bool) { return "", false }
	actAlarmRinging = func() *alarm.Ring { return nil }
	actRingStop = func() bool { *did = append(*did, "stop"); return true }
	actRingSnooze = func() bool { *did = append(*did, "snooze"); return true }
	actCard = func() (notify.Notification, bool) { return notify.Notification{}, false }
	actCardTap = func(id string) bool { *did = append(*did, "tap "+id); return true }
	actVoiceBusy = func() bool { return false }
	actVoiceStop = func() { *did = append(*did, "voice") }
	return did
}

// Only what the view was asked to show is ended, and only while it is still what is up.
func TestPanelActOnlyWhatIsShownAndUp(t *testing.T) {
	timing := func() { actTimerRinging = func() (string, bool) { return "pasta", true } }
	waking := func() { actAlarmRinging = func() *alarm.Ring { return &alarm.Ring{Label: "Wake up"} } }
	card := func(n notify.Notification) func() {
		return func() { actCard = func() (notify.Notification, bool) { return n, true } }
	}
	washer := notify.Notification{ID: "7", Title: "Washer", Message: "Done."}
	critical, buttons, own := washer, washer, washer
	critical.Critical, buttons.Buttons, own.Own = true, []notify.Button{{}}, true

	timerItem := addonapi.KeptItem{What: addonapi.KeepTimer, Label: "pasta"}
	alarmItem := addonapi.KeptItem{What: addonapi.KeepAlarm, Label: "Wake up"}
	washerItem := addonapi.KeptItem{What: addonapi.KeepNotify, Title: "Washer", Message: "Done."}
	voiceItem := addonapi.KeptItem{What: addonapi.KeepVoice}

	for _, c := range []struct {
		name  string
		up    []func()
		do    string
		shown []addonapi.KeptItem
		did   []string // empty: refused
	}{
		{"a timer stops", []func(){timing}, addonapi.ActRingStop, []addonapi.KeptItem{timerItem}, []string{"stop"}},
		{"an alarm snoozes", []func(){waking, timing}, addonapi.ActRingSnooze, []addonapi.KeptItem{timerItem, alarmItem}, []string{"snooze"}},
		{"nothing rings", nil, addonapi.ActRingStop, []addonapi.KeptItem{timerItem}, nil},
		{"a timer is not put off", []func(){timing}, addonapi.ActRingSnooze, []addonapi.KeptItem{timerItem, alarmItem}, nil},
		{"an alarm that came since", []func(){timing, waking}, addonapi.ActRingStop, []addonapi.KeptItem{timerItem}, nil},
		{"another timer by now", []func(){timing}, addonapi.ActRingStop, []addonapi.KeptItem{{What: addonapi.KeepTimer, Label: "eggs"}}, nil},
		{"a card goes", []func(){card(washer)}, addonapi.ActNotifyDismiss, []addonapi.KeptItem{washerItem}, []string{"tap 7"}},
		{"a critical one", []func(){card(critical)}, addonapi.ActNotifyDismiss, []addonapi.KeptItem{washerItem}, nil},
		{"one with buttons", []func(){card(buttons)}, addonapi.ActNotifyDismiss, []addonapi.KeptItem{washerItem}, nil},
		{"the device's own", []func(){card(own)}, addonapi.ActNotifyDismiss, []addonapi.KeptItem{washerItem}, nil},
		{"another card by now", []func(){card(notify.Notification{ID: "8", Message: "Door."})}, addonapi.ActNotifyDismiss, []addonapi.KeptItem{washerItem}, nil},
		{"the turn ends", []func(){func() { actVoiceBusy = func() bool { return true } }}, addonapi.ActVoiceStop, []addonapi.KeptItem{voiceItem}, []string{"voice"}},
		{"no turn by now", nil, addonapi.ActVoiceStop, []addonapi.KeptItem{voiceItem}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			did := actSeams(t)
			for _, up := range c.up {
				up()
			}
			err := (&device{}).PanelAct(c.do, c.shown)
			var e *addonapi.Error
			if len(c.did) == 0 && (!errors.As(err, &e) || e.Code != addonapi.CodeNotFound) {
				t.Fatalf("%v, want it refused", err)
			}
			if len(c.did) != 0 && err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*did, c.did) {
				t.Fatalf("did %v, want %v", *did, c.did)
			}
		})
	}
}

// The device's own: a ringing timer stops and a card goes.
func TestPanelActEndsTheDevicesOwn(t *testing.T) {
	run, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = timer.Get().Run(run) }()
	t.Cleanup(func() { timer.Get().Stop(); stop(); <-done })
	timer.Get().Start("pasta", 10*time.Millisecond)
	ringing := func(want bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, up := timer.Get().RingingName(); up == want {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("ringing stayed %v", !want)
			}
		}
	}
	ringing(true)
	if err := (&device{}).PanelAct(addonapi.ActRingStop, []addonapi.KeptItem{{What: addonapi.KeepTimer, Label: "pasta"}}); err != nil {
		t.Fatal(err)
	}
	ringing(false)

	if err := notify.Get().Notify("The washing is done.", "Washer", "", "", "", "", 60); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { notify.Get().Dismiss() })
	n, up := notify.Get().Card()
	if !up {
		t.Fatal("no card")
	}
	shown := []addonapi.KeptItem{{What: addonapi.KeepNotify, Title: n.Title, Message: n.Message, Icon: n.Icon}}
	if err := (&device{}).PanelAct(addonapi.ActNotifyDismiss, shown); err != nil {
		t.Fatal(err)
	}
	if _, up := notify.Get().Card(); up {
		t.Fatal("the card is still up")
	}
}
