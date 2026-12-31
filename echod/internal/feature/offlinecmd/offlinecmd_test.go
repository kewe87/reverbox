package offlinecmd

import (
	"errors"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

func timerOf(d time.Duration) Command { return Command{Kind: Timer, Length: d} }
func at(h, m int) Command             { return Command{Kind: Alarm, Hour: h, Minute: m} }
func on(day string, h, m int) Command { return Command{Kind: Alarm, Day: day, Hour: h, Minute: m} }

var (
	stop  = Command{Kind: Stop}
	clock = Command{Kind: Clock}
)

func TestSentences(t *testing.T) {
	for lang, cases := range map[string]map[string]Command{
		"de": {
			"Stell einen Timer auf 10 Minuten.":            timerOf(10 * time.Minute),
			"stell einen Timer auf zehn Minuten":           timerOf(10 * time.Minute),
			"Stelle bitte einen Timer für 90 Sekunden":     timerOf(90 * time.Second),
			"Timer 5 Minuten":                              timerOf(5 * time.Minute),
			"Mach mir einen 10-Minuten-Timer":              timerOf(10 * time.Minute),
			"Timer auf eine Stunde und 30 Minuten":         timerOf(90 * time.Minute),
			"Timer auf ein Minute ein":                     timerOf(time.Minute),
			"Timer für eine halbe Stunde":                  timerOf(30 * time.Minute),
			"Timer auf einundzwanzig Minuten an":           timerOf(21 * time.Minute),
			"Starte den Timer auf fünfundvierzig Sekunden": timerOf(45 * time.Second),
			"Wecker um halb sieben":                        at(6, 30),
			"Stell den Wecker auf 7 Uhr 30.":               at(7, 30),
			"Stell einen Wecker für 6:45 Uhr ein":          at(6, 45),
			"Weck mich um sieben":                          at(7, 0),
			"Weck mich morgen um halb sieben":              on("tomorrow", 6, 30),
			"Wecker heute Abend um acht":                   on("today", 20, 0),
			"Wecker morgen früh um 7 Uhr":                  on("tomorrow", 7, 0),
			"Wecker um 7 Uhr abends":                       at(19, 0),
			"Wecker auf viertel nach sechs":                at(6, 15),
			"Wecker auf Viertel vor sieben":                at(6, 45),
			"Wecker auf dreiviertel sieben":                at(6, 45),
			"Wecker um fünf vor halb sieben":               at(6, 25),
			"Wecker um 10 nach 7":                          at(7, 10),
			"Wecker um halb eins mittags":                  at(12, 30),
			"Wecker um halb zwölf vormittags":              at(11, 30),
			"Wecker um halb zwölf nachts":                  at(23, 30),
			"Wecker um ein Uhr":                            at(1, 0),
			"Wecker um Mitternacht":                        at(0, 0),
			"Stopp!":                                       stop,
			"Timer aus":                                    stop,
			"Wie spät ist es?":                             clock,
			"Wie viel Uhr ist es":                          clock,
		},
		"en": {
			"Set a timer for 10 minutes.":            timerOf(10 * time.Minute),
			"set a ten minute timer":                 timerOf(10 * time.Minute),
			"Timer for an hour and a half":           timerOf(90 * time.Minute),
			"Set a timer for twenty five seconds":    timerOf(25 * time.Second),
			"Start a timer for 1 hour and 5 minutes": timerOf(65 * time.Minute),
			"Wake me at half past six":               at(6, 30),
			"Set an alarm for 7:30 a.m.":             at(7, 30),
			"Alarm at seven thirty PM":               at(19, 30),
			"Set an alarm for six forty five":        at(6, 45),
			"Set the alarm for quarter to seven":     at(6, 45),
			"Set an alarm for twenty to 7":           at(6, 40),
			"Wake me up at 7 o'clock tomorrow":       on("tomorrow", 7, 0),
			"Set an alarm for seven oh five":         at(7, 5),
			"Set an alarm for 9 tonight":             on("today", 21, 0),
			"Set an alarm for 12 pm":                 at(12, 0),
			"Set an alarm for 12 am":                 at(0, 0),
			"Set an alarm for noon":                  at(12, 0),
			"Stop.":                                  stop,
			"Stop the alarm":                         stop,
			"What time is it?":                       clock,
			"What's the time":                        clock,
		},
	} {
		for heard, want := range cases {
			got, ok := Parse(lang, heard, "")
			if !ok || got != want {
				t.Errorf("%s %q: %+v %v, want %+v", lang, heard, got, ok, want)
			}
		}
	}
}

// Half a sentence, more than one thing, and a time that could be two times do nothing.
func TestNotUnderstoodDoesNothing(t *testing.T) {
	for lang, cases := range map[string][]string{
		"de": {
			"", "Stell einen Timer", "Stell einen Timer auf", "Stell einen Timer auf 10", "Timer auf 10 Minuten und",
			"Stell keinen Timer auf 10 Minuten", "Stell einen Timer auf 10 Minuten und mach das Licht an",
			"Timer auf 0 Minuten", "Timer auf 30 Stunden", "Timer auf 5 Sekunden 2 Stunden",
			"Stell den Wecker", "Wecker um", "Wecker um halb", "Wecker um halb eins", "Wecker um viertel sieben",
			"Wecker um 25 Uhr", "Wecker um 7 Uhr 61", "Wecker um 3 Uhr abends", "Wecker um 14 Uhr morgens",
			"Wecker heute morgen um 7 Uhr abends", "Wecker am Montag um 7", "Wecker jeden Tag um 7",
			"Mach das Licht an", "Stopp die Musik im Bad", "Wie spät ist es morgen", "Wie wird das Wetter",
			"Vielen Dank.",
		},
		"en": {
			"Set a timer", "Set a timer for", "Set a timer for 10", "Set an alarm for", "Set an alarm for half",
			"Set an alarm for half past", "Set an alarm for half past 0", "Set an alarm for 3 in the evening",
			"Don't stop", "Turn on the lights", "Thank you.",
		},
	} {
		for _, heard := range cases {
			if got, ok := Parse(lang, heard, ""); ok {
				t.Errorf("%s %q was understood: %+v", lang, heard, got)
			}
		}
	}
}

func TestTheWakeWordAtTheStartIsNotPartOfTheSentence(t *testing.T) {
	for _, heard := range []string{"Hey Jarvis, stopp.", "Jarvis stopp"} {
		if c, ok := Parse("de", heard, "Hey Jarvis"); !ok || c != stop {
			t.Errorf("%q: %+v %v", heard, c, ok)
		}
	}
	if _, ok := Parse("de", "Jarvis stopp", ""); ok {
		t.Error("a word that is not the wake word's was left out")
	}
}

func TestEveryLanguageFileReads(t *testing.T) {
	names, _ := files.ReadDir("lang")
	if len(names) != len(languages()) || languages()["de"] == nil || languages()["en"] == nil {
		t.Fatalf("%d files, %d languages read", len(names), len(languages()))
	}
}

type done struct {
	timers    []time.Duration
	alarms    []string
	confirmed [][]speaker.Note
	failed    int
}

func rig(t *testing.T, ringing bool, when time.Time) *done {
	t.Helper()
	config.Use(t.TempDir() + "/state.json")
	d := &done{}
	wasNow, wasTimer, wasAlarm, wasStop, wasConfirm, wasFail := now, startTimer, setAlarm, stopRing, confirm, fail
	t.Cleanup(func() {
		now, startTimer, setAlarm, stopRing, confirm, fail = wasNow, wasTimer, wasAlarm, wasStop, wasConfirm, wasFail
	})
	now = func() time.Time { return when }
	startTimer = func(l time.Duration) { d.timers = append(d.timers, l) }
	setAlarm = func(h, m int, date string) error {
		if h == 13 {
			return errors.New("no")
		}
		d.alarms = append(d.alarms, time.Date(0, 1, 1, h, m, 0, 0, time.UTC).Format("15:04 ")+date)
		return nil
	}
	stopRing = func() bool { return ringing }
	confirm = func(n []speaker.Note) { d.confirmed = append(d.confirmed, n) }
	fail = func([]speaker.Note) { d.failed++ }
	return d
}

var noonish = time.Date(2026, 3, 31, 12, 0, 0, 0, time.Local)

// act runs a command as a turn does where nothing speaks: the tone follows at once.
func act(heard string) string {
	say, tone := handler{}.Act(heard, "")
	tone()
	return say
}

func TestActingOnWhatWasHeard(t *testing.T) {
	d := rig(t, false, noonish)
	for heard, want := range map[string]string{
		"set a timer for 10 minutes": "Timer for ten minutes.",
		"set an alarm for 7":         "Alarm set for seven a.m., tomorrow.",
		"set an alarm for 9 tonight": "Alarm set for nine p.m., today.",
	} {
		if got := act(heard); got != want {
			t.Errorf("%q: said %q, want %q", heard, got, want)
		}
	}
	if len(d.timers) != 1 || d.timers[0] != 10*time.Minute || len(d.alarms) != 2 || len(d.confirmed) != 3 || d.failed != 0 {
		t.Fatalf("%+v", d)
	}
	// Each of these does nothing but sound the failure: a time today gone by, an alarm refused, nothing
	// ringing to stop, a sentence that is not one, and the time where nothing can say it.
	for i, c := range []struct{ heard, say string }{
		{"set an alarm for 7 today", "That time has already passed today."},
		{"set an alarm for 13:00", ""},
		{"stop", "Nothing is ringing."},
		{"set a timer for", "I did not get that."},
		{"what time is it", "It is twelve noon."},
	} {
		if got := act(c.heard); got != c.say {
			t.Errorf("%q: said %q, want %q", c.heard, got, c.say)
		}
		if d.failed != i+1 || len(d.timers) != 1 || len(d.alarms) != 2 || len(d.confirmed) != 3 {
			t.Errorf("%q: %+v", c.heard, d)
		}
	}
}

func TestStopEndsWhatRings(t *testing.T) {
	d := rig(t, true, noonish)
	if say := act("stop"); say != "Stopped." || d.failed != 0 || len(d.confirmed) != 1 {
		t.Errorf("%q %+v", say, d)
	}
}

// The answers name the value understood, as these sentences and no others.
func TestTheAnswerNamesTheValue(t *testing.T) {
	day := func(h, m int) time.Time { return time.Date(2026, 3, 31, h, m, 0, 0, time.Local) }
	for got, want := range map[string]string{
		timerAnswer("de", 10*time.Minute):                                 "Timer auf zehn Minuten.",
		timerAnswer("de", 14*time.Minute):                                 "Timer auf vierzehn Minuten.",
		timerAnswer("de", time.Hour+time.Minute+21*time.Second):           "Timer auf eine Stunde, eine Minute und einundzwanzig Sekunden.",
		timerAnswer("de", 24*time.Hour):                                   "Timer auf vierundzwanzig Stunden.",
		timerAnswer("en", 90*time.Second):                                 "Timer for one minute and thirty seconds.",
		alarmAnswer("de", "tomorrow", 6, 30):                              "Wecker um halb sieben, morgen.",
		alarmAnswer("de", "today", 18, 30):                                "Wecker um achtzehn Uhr dreißig, heute.",
		alarmAnswer("de", "today", 0, 30):                                 "Wecker um null Uhr dreißig, heute.",
		alarmAnswer("de", "today", 1, 0):                                  "Wecker um ein Uhr, heute.",
		alarmAnswer("en", "tomorrow", 6, 30):                              "Alarm set for six thirty a.m., tomorrow.",
		alarmAnswer("en", "tomorrow", 19, 0):                              "Alarm set for seven p.m., tomorrow.",
		clockAnswer("de", day(7, 30)):                                     "Es ist sieben Uhr dreißig.",
		clockAnswer("en", day(7, 5)):                                      "It is seven oh five a.m.",
		clockAnswer("en", day(21, 0)):                                     "It is nine p.m.",
		clockAnswer("en", day(12, 0)):                                     "It is twelve noon.",
		clockAnswer("en", day(0, 5)):                                      "It is twelve oh five a.m.",
		clockAnswer("en", day(0, 0)):                                      "It is midnight.",
		alarmAnswer("xx", "today", 7, 0) + timerAnswer("xx", time.Second): "",
	} {
		if got != want {
			t.Errorf("said %q, want %q", got, want)
		}
	}
}

// Every time and length that can be answered is said whole, in words that are read back as the same
// value.
func TestEveryAnswerReadsBackAsItsValue(t *testing.T) {
	for _, lang := range []string{"de", "en"} {
		a := &languages()[lang].Answers
		set := map[string]string{"de": "wecker um ", "en": "set an alarm for "}[lang]
		for at := range 24 * 60 {
			for _, list := range [][]timeSaid{a.Time, a.AlarmTime} {
				words := a.timeIn(list, at/60, at%60)
				got, ok := Parse(lang, set+words, "")
				if !ok || got.Hour*60+got.Minute != at {
					t.Fatalf("%s %02d:%02d said %q, read as %+v %v", lang, at/60, at%60, words, got, ok)
				}
			}
		}
		set = map[string]string{"de": "timer auf ", "en": "set a timer for "}[lang]
		for s := 1; s <= 24*3600; s += 1 + s/3600*59 {
			d := time.Duration(s) * time.Second
			got, ok := Parse(lang, set+a.length(d), "")
			if !ok || got.Length != d {
				t.Fatalf("%s %v said %q, read as %+v %v", lang, d, a.length(d), got, ok)
			}
		}
		for name, s := range a.Sentences {
			if s == "" {
				t.Errorf("%s: sentence %s is empty", lang, name)
			}
		}
		if len(a.Numbers) != 60 || len(a.Sentences) != 8 {
			t.Errorf("%s: %d numbers, %d sentences", lang, len(a.Numbers), len(a.Sentences))
		}
	}
}

// Without a server set, or in a language with no words, there is nothing to send speech to.
func TestRecognizerOnlyWhereSetAndUnderstood(t *testing.T) {
	config.Use(t.TempDir() + "/state.json")
	if _, _, ok := (handler{}).Recognizer(); ok {
		t.Fatal("a recognizer with none set")
	}
	if err := config.Set().OfflineSTT("127.0.0.1:10300"); err != nil {
		t.Fatal(err)
	}
	for screen, want := range map[string]string{"": "en", "de": "de", "xx": ""} {
		if err := config.Set().Screen().Language(screen); err != nil {
			t.Fatal(err)
		}
		_, lang, ok := handler{}.Recognizer()
		if ok != (want != "") || lang != want {
			t.Errorf("screen language %q: %q %v", screen, lang, ok)
		}
	}
}
