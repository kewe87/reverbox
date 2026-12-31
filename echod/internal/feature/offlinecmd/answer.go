package offlinecmd

// The sentences that answer a command, spoken by the speech server where it can (feature/voice). They
// name the value understood, so that a number heard wrong in a noisy room is noticed. They are data,
// under "answers" in lang/<code>.json: every sentence there is can be made from the templates and the
// value ranges there, so a server can put them together from parts it has prepared.

import (
	"strconv"
	"strings"
	"time"
)

type answers struct {
	// Numbers are the words for 0 to 59, and HourWords what an hour is called where that differs.
	Numbers   []string          `json:"numbers"`
	HourWords map[string]string `json:"hourWords"`
	// Length is how a timer's length is put together: each part it has, the larger first.
	Length struct {
		Hour   lengthPart `json:"hour"`
		Minute lengthPart `json:"minute"`
		Second lengthPart `json:"second"`
		Two    string     `json:"two"`
		Three  string     `json:"three"`
	} `json:"length"`
	// Time is how the clock is read out, and AlarmTime how an alarm's time is: the first that covers
	// the hour and the minute.
	Time      []timeSaid `json:"time"`
	AlarmTime []timeSaid `json:"alarmTime"`
	// Sentences are the answers, with {length}, {time} and {alarmTime} for the above.
	Sentences map[string]string `json:"sentences"`
}

// lengthPart is one unit of a length: One for 1, Many with {n} for the rest of Values (first and last).
type lengthPart struct {
	One    string `json:"one"`
	Many   string `json:"many"`
	Values [2]int `json:"values"`
}

// timeSaid is how the times in a range of hours and minutes are said, with {hour}, {next} (the hour
// after) and {minute}.
type timeSaid struct {
	Hours   [2]int `json:"hours"`
	Minutes [2]int `json:"minutes"`
	Say     string `json:"say"`
}

// sentence is the answer of that name, "" where the language has none.
func sentence(lang, name string, fill ...string) string {
	l := languages()[lang]
	if l == nil {
		return ""
	}
	return strings.NewReplacer(fill...).Replace(l.Answers.Sentences[name])
}

// word is the word for n, "" past the list: the sentence it would be in is then not said.
func (a *answers) word(n int) string {
	if n < 0 || n >= len(a.Numbers) {
		return ""
	}
	return a.Numbers[n]
}

func (a *answers) hourWord(h int) string {
	if w, ok := a.HourWords[strconv.Itoa(h)]; ok {
		return w
	}
	return a.word(h)
}

// length is d in words, to the second.
func (a *answers) length(d time.Duration) string {
	s := int(d / time.Second)
	var parts []string
	for _, p := range []struct {
		n    int
		part lengthPart
	}{{s / 3600, a.Length.Hour}, {s / 60 % 60, a.Length.Minute}, {s % 60, a.Length.Second}} {
		switch {
		case p.n == 0:
		case p.n == 1:
			parts = append(parts, p.part.One)
		default:
			parts = append(parts, strings.ReplaceAll(p.part.Many, "{n}", a.word(p.n)))
		}
	}
	switch len(parts) {
	case 1:
		return parts[0]
	case 2:
		return strings.NewReplacer("{a}", parts[0], "{b}", parts[1]).Replace(a.Length.Two)
	case 3:
		return strings.NewReplacer("{a}", parts[0], "{b}", parts[1], "{c}", parts[2]).Replace(a.Length.Three)
	}
	return ""
}

// timeIn is hour and minute said the first way of list that covers them.
func (a *answers) timeIn(list []timeSaid, hour, minute int) string {
	for _, t := range list {
		if hour >= t.Hours[0] && hour <= t.Hours[1] && minute >= t.Minutes[0] && minute <= t.Minutes[1] {
			return strings.NewReplacer("{hour}", a.hourWord(hour), "{next}", a.hourWord(hour+1), "{minute}", a.word(minute)).Replace(t.Say)
		}
	}
	return ""
}

// timerAnswer, alarmAnswer and clockAnswer are the sentences naming a value; "" where the language
// cannot say it.
func timerAnswer(lang string, d time.Duration) string {
	if l := languages()[lang]; l != nil {
		if v := l.Answers.length(d); v != "" {
			return sentence(lang, "timer", "{length}", v)
		}
	}
	return ""
}

func alarmAnswer(lang, day string, hour, minute int) string {
	if l := languages()[lang]; l != nil {
		if v := l.Answers.timeIn(l.Answers.AlarmTime, hour, minute); v != "" {
			name := "alarmToday"
			if day == "tomorrow" {
				name = "alarmTomorrow"
			}
			return sentence(lang, name, "{alarmTime}", v)
		}
	}
	return ""
}

func clockAnswer(lang string, t time.Time) string {
	if l := languages()[lang]; l != nil {
		if v := l.Answers.timeIn(l.Answers.Time, t.Hour(), t.Minute()); v != "" {
			return sentence(lang, "clock", "{time}", v)
		}
	}
	return ""
}
