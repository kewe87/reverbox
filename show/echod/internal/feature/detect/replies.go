package detect

import (
	"log/slog"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/feature/talkback"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// Wake word during replies. Some voices score as the wake word on the device's own microphones: on a
// Show 8 2nd gen saying "Hey Jarvis" replies, 5 of 154 were turned down for a near miss of the wake word,
// with nobody speaking (2026-12-15). Off, a wake word does nothing while the device speaks: it neither
// stops the reply nor turns it down. The stop word still stops it, but one only half heard no longer turns
// it down (quietReply, nearmiss.go). Over a ring the wake words are heard as ever, and a ring or a call is
// still turned down for a half heard stop. On unless the owner turns it off, and off to begin with in the
// Reverbox edition (config.Defaults). During a call none of this applies to the wake words (speakingOver).

// wakeInReplies is whether the wake words are heard over the device's own voice.
func wakeInReplies() bool { return !config.Get().Wake.DeafInReplies }

// voiceSounding is whether a reply or an announcement is playing. A variable, for the tests.
var voiceSounding = func() bool { return speaker.Get().VoiceSounding() }

// speakingOver is whether a reply or an announcement keeps the wake words out now, with a call in phase.
// Not during a call: its far end plays as voice, and Wake word during calls alone decides there.
func speakingOver(phase phone.Phase) bool {
	return phase == phone.Idle && !wakeInReplies() && voiceSounding()
}

// offerCandidate offers a wake the device was not sure of to be confirmed (config.OnHA), unless the
// microphones are somebody else's or the device is speaking with Wake word during replies off.
func offerCandidate(slot int, offer func()) {
	if phone.Get().Busy() || talkback.Get().Busy() || voice.Get().HomeAssistantHears(slot) || speakingOver(phone.Idle) {
		return
	}
	offer()
}

func newInRepliesEntity(d *Detect) *esphome.Switch {
	sw := &esphome.Switch{
		Base: esphome.Base{
			ObjectID: "wake_word_during_replies",
			DeviceID: component.DeviceMicrophone,
			Name:     "Wake word during replies",
			Icon:     "mdi:account-voice",
			Category: esphome.CategoryConfig,
		},
	}
	sw.OnCommand = func(on bool) { _ = d.SetWakeInReplies(on) }
	return sw
}

// SetWakeInReplies turns Wake word during replies on or off, from Home Assistant, the setup page or the
// screen.
func (d *Detect) SetWakeInReplies(on bool) error {
	if err := config.Set().DeafInReplies(!on); err != nil {
		slog.Error("saving a setting failed", "setting", d.inReplies.ObjectID, "err", err)
		d.inReplies.Set(wakeInReplies())
		return err
	}
	d.inReplies.Set(on)
	slog.Info("setting changed", "setting", d.inReplies.ObjectID, "using", on)
	return nil
}
