// Package offlinecmd is what the device still understands while Home Assistant is away: a timer, an
// alarm, stop and the time of day, from the words a speech recognizer of the owner's own wrote down
// (feature/voice, offline.go).
//
// The words of each language are data (lang/<code>.json), so that a language is added with a file and no
// code. The whole sentence has to be understood: anything left over, two readings, or a time that could
// be two times does nothing.
package offlinecmd

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Kind is what was asked for.
type Kind int

const (
	Timer Kind = iota + 1
	Alarm
	Stop
	Clock
)

// Command is a sentence understood.
type Command struct {
	Kind Kind
	// Length is a timer's.
	Length time.Duration
	// Hour and Minute are an alarm's, and Day is "today", "tomorrow", or "" for the next time it is
	// that o'clock.
	Hour, Minute int
	Day          string
}

// longest is the longest timer taken by voice.
const longest = 24 * time.Hour

// language is one file of lang/. Words are matched in lower case with the punctuation taken out.
type language struct {
	// Numbers are the words for numbers, and Compose how a ten ({t}) and a one ({u}) make the rest up
	// to 99.
	Numbers map[string]int `json:"numbers"`
	Compose []string       `json:"compose"`
	// One are the words that are 1 where a unit of time follows.
	One []string `json:"one"`
	// Phrases are said one way and read as another, before anything else.
	Phrases map[string]string `json:"phrases"`
	// Filler is left out wherever it is said.
	Filler []string `json:"filler"`
	// Units are the words for a length of time, in seconds, and And what may stand between two.
	Units map[string]int `json:"units"`
	And   []string       `json:"and"`
	// When are the words for a day ("today", "tomorrow") or a half of it ("am", "pm", "noon",
	// "evening", "night"), or both, which an alarm may have anywhere in it.
	When map[string]string `json:"when"`
	// The sentences: patterns over the words that are left, {length} and {time} standing for those.
	Timer []string `json:"timer"`
	Alarm []string `json:"alarm"`
	Stop  []string `json:"stop"`
	Clock []string `json:"clock"`
	// Times are the ways a time of day is said.
	Times []timeForm `json:"times"`
	// Answers are the sentences said back (answer.go).
	Answers answers `json:"answers"`

	numbers  replacer
	phrases  replacer
	when     replacer
	patterns []pattern
}

// timeForm reads one way of saying a time: group h is the hour and m the minutes, and the time is h
// o'clock, Offset minutes on, plus (or with Back, less) m. Relative is a time counted from another
// hour ("half past six"), which takes an hour of 1 to 12.
type timeForm struct {
	Pattern  string `json:"pattern"`
	Offset   int    `json:"offset"`
	Back     bool   `json:"back"`
	Relative bool   `json:"relative"`
	re       *regexp.Regexp
}

type pattern struct {
	kind Kind
	re   *regexp.Regexp
}

//go:embed lang/*.json
var files embed.FS

var languages = sync.OnceValue(func() map[string]*language {
	out := map[string]*language{}
	names, _ := fs.Glob(files, "lang/*.json")
	for _, name := range names {
		b, err := files.ReadFile(name)
		var l *language
		if err == nil {
			l, err = load(b)
		}
		if err != nil {
			slog.Error("offline commands: a language could not be read", "file", name, "err", err)
			continue
		}
		out[strings.TrimSuffix(strings.TrimPrefix(name, "lang/"), ".json")] = l
	}
	return out
})

func load(b []byte) (*language, error) {
	l := &language{}
	if err := json.Unmarshal(b, l); err != nil {
		return nil, err
	}
	numbers := map[string]string{}
	for word, n := range l.Numbers {
		numbers[word] = strconv.Itoa(n)
	}
	for _, form := range l.Compose {
		for ten, t := range l.Numbers {
			for one, u := range l.Numbers {
				if t >= 20 && t%10 == 0 && u >= 1 && u <= 9 {
					word := strings.NewReplacer("{t}", ten, "{u}", one).Replace(form)
					numbers[word] = strconv.Itoa(t + u)
				}
			}
		}
	}
	l.numbers, l.phrases, l.when = newReplacer(numbers), newReplacer(l.Phrases), newReplacer(l.When)
	for kind, list := range map[Kind][]string{Timer: l.Timer, Alarm: l.Alarm, Stop: l.Stop, Clock: l.Clock} {
		for _, p := range list {
			p = strings.NewReplacer("{length}", `(?P<length>.+?)`, "{time}", `(?P<time>.+?)`).Replace(p)
			re, err := regexp.Compile(`^(?:` + p + `)$`)
			if err != nil {
				return nil, fmt.Errorf("pattern %q: %w", p, err)
			}
			l.patterns = append(l.patterns, pattern{kind, re})
		}
	}
	for i := range l.Times {
		re, err := regexp.Compile(`^(?:` + l.Times[i].Pattern + `)$`)
		if err != nil {
			return nil, fmt.Errorf("time %q: %w", l.Times[i].Pattern, err)
		}
		if re.SubexpIndex("h") < 0 {
			return nil, errors.New("a time pattern with no hour: " + l.Times[i].Pattern)
		}
		l.Times[i].re = re
	}
	return l, nil
}

// Languages are the codes there are words for, in order.
func Languages() []string {
	return slices.Sorted(maps.Keys(languages()))
}

// replacer swaps runs of words for others, the longest run first.
type replacer struct {
	to      map[string]string
	longest int
}

func newReplacer(m map[string]string) replacer {
	r := replacer{to: m}
	for from := range m {
		r.longest = max(r.longest, len(strings.Fields(from)))
	}
	return r
}

// run is words with the runs swapped, and what each swapped run became.
func (r replacer) run(words []string) (out, found []string) {
	for i := 0; i < len(words); {
		n := min(r.longest, len(words)-i)
		for ; n > 0; n-- {
			if to, ok := r.to[strings.Join(words[i:i+n], " ")]; ok {
				out = append(out, strings.Fields(to)...)
				found = append(found, to)
				break
			}
		}
		if n == 0 {
			out = append(out, words[i])
			n = 1
		}
		i += n
	}
	return out, found
}

var (
	dayHalves = regexp.MustCompile(`\b([ap])\. ?m\b\.?`)
	dotted    = regexp.MustCompile(`(\d)\.(\d\d)\b`)
	joined    = regexp.MustCompile(`(\d)(\pL)`)
)

// split is a transcript as words: lower case, no punctuation but the colon in a time.
func split(text string) []string {
	text = strings.ToLower(text)
	text = dayHalves.ReplaceAllString(text, "${1}m")
	text = dotted.ReplaceAllString(text, "$1:$2")
	text = strings.NewReplacer("'", "", "’", "").Replace(text)
	text = joined.ReplaceAllString(text, "$1 $2")
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != ':'
	})
	for i := range words {
		words[i] = strings.Trim(words[i], ":")
	}
	return slices.DeleteFunc(words, func(w string) bool { return w == "" })
}

// Parse reads what was heard in lang; phrase is the wake word's, which the transcript may begin with.
// ok is false for anything not understood as exactly one thing.
func Parse(lang, heard, phrase string) (Command, bool) {
	l := languages()[lang]
	if l == nil {
		return Command{}, false
	}
	words := slices.DeleteFunc(split(heard), func(w string) bool { return slices.Contains(l.Filler, w) })
	for wake := split(phrase); len(words) > 0 && slices.Contains(wake, words[0]); {
		words = words[1:]
	}
	words, _ = l.phrases.run(words)
	words, _ = l.numbers.run(words)
	for i := range len(words) - 1 {
		if slices.Contains(l.One, words[i]) && l.Units[words[i+1]] > 0 {
			words[i] = "1"
		}
	}

	// The day and the half of it are taken out first: they may stand anywhere in an alarm.
	rest, when := l.when.run(words)
	var day, half string
	if len(when) > 0 {
		for _, w := range strings.Fields(strings.Join(when, " ")) {
			into := &half
			if w == "today" || w == "tomorrow" {
				into = &day
			}
			if *into != "" && *into != w {
				return Command{}, false
			}
			*into = w
		}
		// run puts the meaning where the words were; here they go altogether.
		rest = without(words, l.when)
	}

	found := map[Command]bool{}
	for _, p := range l.patterns {
		sentence := strings.Join(words, " ")
		if p.kind == Alarm {
			sentence = strings.Join(rest, " ")
		}
		m := p.re.FindStringSubmatch(sentence)
		if m == nil {
			continue
		}
		c := Command{Kind: p.kind}
		ok := true
		switch p.kind {
		case Timer:
			c.Length, ok = l.length(group(p.re, m, "length"))
		case Alarm:
			c.Day = day
			c.Hour, c.Minute, ok = l.clockTime(group(p.re, m, "time"), half)
		}
		if ok {
			found[c] = true
		}
	}
	if len(found) != 1 {
		return Command{}, false
	}
	for c := range found {
		return c, true
	}
	return Command{}, false
}

// without is words less the runs r knows.
func without(words []string, r replacer) []string {
	blank := replacer{to: map[string]string{}, longest: r.longest}
	for from := range r.to {
		blank.to[from] = ""
	}
	out, _ := blank.run(words)
	return out
}

func group(re *regexp.Regexp, m []string, name string) string {
	if i := re.SubexpIndex(name); i >= 0 {
		return m[i]
	}
	return ""
}

// length reads "1 hour and 30 minutes": numbers each with their unit, the larger unit first.
func (l *language) length(s string) (time.Duration, bool) {
	var total time.Duration
	words := strings.Fields(s)
	last := 0
	for i := 0; i < len(words); i += 2 {
		if i > 0 && slices.Contains(l.And, words[i]) {
			i++
		}
		if i+1 >= len(words) {
			return 0, false
		}
		n, err := strconv.Atoi(words[i])
		unit := l.Units[words[i+1]]
		if err != nil || n < 0 || n > int(longest/time.Second) || unit == 0 || last != 0 && unit >= last {
			return 0, false
		}
		last = unit
		total += time.Duration(n) * time.Duration(unit) * time.Second
	}
	return total, total > 0 && total <= longest
}

// clockTime reads a time of day, half being which half of the day was said with it.
func (l *language) clockTime(s, half string) (hour, minute int, ok bool) {
	var found []int
	for _, f := range l.Times {
		m := f.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		if t, ok := f.minutes(group(f.re, m, "h"), group(f.re, m, "m"), half); ok && !slices.Contains(found, t) {
			found = append(found, t)
		}
	}
	sort.Ints(found)
	if len(found) != 1 {
		return 0, 0, false
	}
	return found[0] / 60, found[0] % 60, true
}

// minutes is the time in minutes after midnight.
func (f timeForm) minutes(hs, ms, half string) (int, bool) {
	h, err := strconv.Atoi(hs)
	if err != nil {
		return 0, false
	}
	m := 0
	if ms != "" {
		if m, err = strconv.Atoi(ms); err != nil || m > 59 {
			return 0, false
		}
	}
	if h > 23 || f.Relative && (h < 1 || h > 12 || ms != "" && m == 0) {
		return 0, false
	}
	if f.Back {
		m = -m
	}
	t := h*60 + f.Offset + m
	// "Half one" with no half of the day said: the middle of the night is not what anyone means by it,
	// and which was meant cannot be told.
	if t < 0 || f.Relative && half == "" && t < 60 {
		return 0, false
	}
	// "12 am" is the hour after midnight, where "12 in the morning" is nobody's way of saying it.
	if half == "am12" {
		if half = "am"; h == 12 && !f.Relative {
			t -= 12 * 60
			return t, true
		}
	}
	at := t / 60
	switch half {
	case "":
	case "am":
		if at >= 12 {
			return 0, false
		}
	case "noon":
		switch {
		case at <= 2:
			t += 12 * 60
		case at < 11 || at > 13:
			return 0, false
		}
	case "pm":
		if h == 12 && !f.Relative {
			break
		}
		if at < 12 {
			t += 12 * 60
		}
	case "evening":
		switch {
		case at >= 17:
		case at >= 5 && at < 12:
			t += 12 * 60
		default:
			return 0, false
		}
	case "night":
		switch {
		case at == 12:
			t -= 12 * 60
		case at >= 9 && at <= 11:
			t += 12 * 60
		case at > 4 && at < 21:
			return 0, false
		}
	default:
		return 0, false
	}
	return t, t < 24*60
}
