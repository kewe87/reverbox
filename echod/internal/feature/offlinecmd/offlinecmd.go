package offlinecmd

import (
	"log/slog"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/alarm"
	"github.com/HuskerMinion/techo5/echod/internal/feature/feedback"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

func init() { voice.SetOffline(handler{}) }

// What a command does and how it is answered; a test stands in.
var (
	now        = time.Now
	startTimer = func(d time.Duration) { timer.Get().Start("", d) }
	setAlarm   = func(hour, minute int, date string) error {
		_, err := alarm.Get().SetOn(hour, minute, 0, "", date)
		return err
	}
	stopRing = func() bool { return ring.IsSounding() && ring.End() }
	confirm  = func(notes []speaker.Note) {
		if !config.Quiet() {
			speaker.Sound().Chime(notes)
		}
	}
	fail = feedback.FailureSaid
)

type handler struct{}

// spoken is the language commands are said in: the screen's, English where none is chosen.
func spoken() string {
	lang, _, _ := strings.Cut(config.Get().Screen.Language, "-")
	if lang == "" {
		return "en"
	}
	return lang
}

// Recognizer is the server set for when Home Assistant is away, where there are words for the language.
func (handler) Recognizer() (addr, lang string, ok bool) {
	addr, lang = config.Get().Wake.OfflineSTT, spoken()
	if addr == "" || languages()[lang] == nil {
		return "", "", false
	}
	return addr, lang, true
}

// Act does what was heard, and says what the answer is: the sentence, and the tone where nothing
// speaks it.
func (handler) Act(heard, phrase string) (say string, tone func()) {
	lang := spoken()
	sound := func(notes []speaker.Note) func() { return func() { confirm(notes) } }
	failure := func() { fail(speaker.FailureSound()) }
	cmd, ok := Parse(lang, heard, phrase)
	if !ok {
		return sentence(lang, "unknown"), failure
	}
	switch cmd.Kind {
	case Timer:
		startTimer(cmd.Length)
		return timerAnswer(lang, cmd.Length), sound(speaker.ToneBTConnect)
	case Alarm:
		t := now()
		date, ok := dateFor(cmd, t)
		if !ok {
			return sentence(lang, "past"), failure
		}
		if err := setAlarm(cmd.Hour, cmd.Minute, date); err != nil {
			slog.Warn("offline commands: the alarm could not be set", "err", err)
			return "", failure
		}
		day := cmd.Day
		if day == "" {
			day = "today"
			if cmd.Hour*60+cmd.Minute <= t.Hour()*60+t.Minute() {
				day = "tomorrow"
			}
		}
		return alarmAnswer(lang, day, cmd.Hour, cmd.Minute), sound(speaker.ToneBTConnect)
	case Stop:
		if !stopRing() {
			return sentence(lang, "nothing"), failure
		}
		return sentence(lang, "stopped"), sound(speaker.ToneBTConnect)
	case Clock:
		// The time is only told, so with nothing to tell it the answer is the failure sound; and not
		// from a clock that is not set.
		if t := now(); t.Year() >= 2025 {
			return clockAnswer(lang, t), failure
		}
	}
	return "", failure
}

// dateFor is the day an alarm is set for, as config.DateLayout, or none for the next time it is that
// o'clock. A time today that has gone by is not a time.
func dateFor(c Command, t time.Time) (string, bool) {
	switch c.Day {
	case "today":
		if c.Hour*60+c.Minute <= t.Hour()*60+t.Minute() {
			return "", false
		}
		return t.Format(config.DateLayout), true
	case "tomorrow":
		return t.AddDate(0, 0, 1).Format(config.DateLayout), true
	}
	return "", true
}
