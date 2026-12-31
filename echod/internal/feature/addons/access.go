package addons

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

// The access history: for each installed add-on, which of the rights that matter it used and which it
// was refused, over the last seven days: the setup page shows it on the add-on's card, and Home
// Assistant is told how often something was refused.
//
// Nothing of what was said, heard, seen or sent is kept, nor any value or web address: a right, the
// address of a refused connection when the kernel says it, when, and how often.

const (
	// AccessNet stands for a refused connection whose address the kernel did not keep.
	AccessNet = "net"

	// accessFile is the history's file in the add-ons' folder.
	accessFile = ".access.json"

	accessDays = 7
	// Bounds: the addresses one add-on has lines for under each right, and the file as a whole. A right
	// used or refused always keeps its own line: only addresses are many enough to need a limit.
	accessTargets   = 24
	accessFileBytes = 256 << 10
	// accessWriteEvery is the most often the history is written, but for the daemon stopping.
	accessWriteEvery = 5 * time.Minute
)

// accessClockSet is before any time this build can run at: a clock showing less is not set yet.
var accessClockSet = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// Access is one add-on's use of one right over the last seven days, or the refusals of it.
type Access struct {
	Right string
	// Target is the IP address of a refused connection, "" when there is none or it is not known.
	Target string
	// Others is the line of the further addresses, past those with a line of their own.
	Others bool
	Denied bool
	Last   time.Time // zero while the clock has not been set
	Count  uint64
}

type accessDay struct {
	Day int64  `json:"d"` // days since 1970, 0 while the clock was not set
	N   uint64 `json:"n"`
}

type accessEntry struct {
	Right  string      `json:"right"`
	Target string      `json:"target,omitempty"`
	Others bool        `json:"others,omitempty"`
	Denied bool        `json:"denied,omitempty"`
	Last   int64       `json:"last"` // seconds since 1970, 0 while the clock was not set
	Days   []accessDay `json:"days"`
}

type accessLog struct {
	mu      sync.Mutex
	path    string
	now     func() time.Time
	addons  map[string][]*accessEntry
	dirty   bool
	written time.Time
}

func newAccessLog(path string, now func() time.Time) *accessLog {
	return &accessLog{path: path, now: now, addons: map[string][]*accessEntry{}}
}

// today is now's day and second, both 0 while the clock is not set.
func (l *accessLog) today() (day, sec int64) {
	now := l.now()
	if now.Before(accessClockSet) {
		return 0, 0
	}
	return now.Unix() / 86400, now.Unix()
}

// add notes n uses of right by add-on id, or refusals. ongoing is a use that goes on (room audio, a
// stream of states): it is one for the day however often it is told, with the time of the latest.
func (l *accessLog) add(id, right, target string, denied, ongoing bool, n uint64) {
	if right != AccessNet && !slices.Contains(addonapi.Capabilities, right) {
		return
	}
	// Only an address can be a target, so that nothing an add-on writes ever gets in.
	if target != "" {
		a, err := netip.ParseAddr(target)
		if err != nil {
			return
		}
		target = a.Unmap().WithZone("").String()
	}
	if n == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	day, sec := l.today()
	l.pruneLocked(day, sec)
	list := l.addons[id]
	others := false
	find := func() *accessEntry {
		for _, e := range list {
			if e.Right == right && e.Target == target && e.Others == others && e.Denied == denied {
				return e
			}
		}
		return nil
	}
	e := find()
	if e == nil && target != "" {
		with := 0
		for _, x := range list {
			if x.Right == right && x.Target != "" {
				with++
			}
		}
		if with >= accessTargets {
			target, others = "", true
			e = find()
		}
	}
	if e == nil {
		e = &accessEntry{Right: right, Target: target, Others: others, Denied: denied}
		list = append(list, e)
		l.addons[id] = list
	}
	i := slices.IndexFunc(e.Days, func(d accessDay) bool { return d.Day == day })
	switch {
	case i < 0:
		e.Days = append(e.Days, accessDay{Day: day, N: n})
	case ongoing:
		if sec-e.Last < 60 {
			return
		}
	default:
		e.Days[i].N += n
	}
	e.Last = sec
	l.dirty = true
}

// shrinkLocked makes the file smaller by an eighth of what may go: the oldest lines with an address
// go into their right's line of further addresses, and once there is none, the oldest refusals of
// ordinary rights go. A right that matters never loses its line. false: nothing more may go.
func (l *accessLog) shrinkLocked() bool {
	type at struct {
		id string
		e  *accessEntry
	}
	var addressed, ordinary []at
	for id, list := range l.addons {
		for _, e := range list {
			switch {
			case e.Target != "":
				addressed = append(addressed, at{id, e})
			case e.Denied && OrdinaryCapability(e.Right):
				ordinary = append(ordinary, at{id, e})
			}
		}
	}
	from, fold := addressed, true
	if len(from) == 0 {
		from, fold = ordinary, false
	}
	if len(from) == 0 {
		return false
	}
	slices.SortFunc(from, func(a, b at) int { return cmp.Compare(a.e.Last, b.e.Last) })
	for _, x := range from[:len(from)/8+1] {
		list := slices.DeleteFunc(l.addons[x.id], func(e *accessEntry) bool { return e == x.e })
		if fold {
			i := slices.IndexFunc(list, func(e *accessEntry) bool {
				return e.Others && e.Right == x.e.Right && e.Denied == x.e.Denied
			})
			if i < 0 {
				x.e.Target, x.e.Others = "", true
				list = append(list, x.e)
			} else {
				list[i].merge(x.e)
			}
		}
		l.addons[x.id] = list
	}
	return true
}

// merge adds what from counted to e.
func (e *accessEntry) merge(from *accessEntry) {
	e.Last = max(e.Last, from.Last)
	for _, d := range from.Days {
		i := slices.IndexFunc(e.Days, func(x accessDay) bool { return x.Day == d.Day })
		if i < 0 {
			e.Days = append(e.Days, d)
		} else {
			e.Days[i].N += d.N
		}
	}
}

// pruneLocked lets go of what is older than seven days, and dates what was noted before the clock was
// set as soon as it is.
func (l *accessLog) pruneLocked(day, sec int64) {
	if day == 0 {
		return
	}
	for id, list := range l.addons {
		list = slices.DeleteFunc(list, func(e *accessEntry) bool {
			if e.Last == 0 {
				e.Last = sec
				l.dirty = true
			}
			for i := range e.Days {
				if e.Days[i].Day == 0 {
					e.Days[i].Day = day
				}
			}
			before := len(e.Days)
			e.Days = slices.DeleteFunc(e.Days, func(d accessDay) bool { return d.Day <= day-accessDays })
			if len(e.Days) != before {
				l.dirty = true
			}
			return len(e.Days) == 0
		})
		if len(list) == 0 {
			delete(l.addons, id)
		} else {
			l.addons[id] = list
		}
	}
}

func (e *accessEntry) access() Access {
	a := Access{Right: e.Right, Target: e.Target, Others: e.Others, Denied: e.Denied}
	if e.Last != 0 {
		a.Last = time.Unix(e.Last, 0)
	}
	for _, d := range e.Days {
		a.Count += d.N
	}
	return a
}

// of is add-on id's history: the refusals first, then the latest first.
func (l *accessLog) of(id string) []Access {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(l.today())
	var out []Access
	for _, e := range l.addons[id] {
		out = append(out, e.access())
	}
	slices.SortFunc(out, func(a, b Access) int {
		if a.Denied != b.Denied {
			if a.Denied {
				return -1
			}
			return 1
		}
		if c := b.Last.Compare(a.Last); c != 0 {
			return c
		}
		return strings.Compare(a.Right+" "+a.Target, b.Right+" "+b.Target)
	})
	return out
}

// refused is how often anything was refused in seven days, and the latest refusal and whose it was.
func (l *accessLog) refused() (n uint64, id string, latest Access) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(l.today())
	for who, list := range l.addons {
		for _, e := range list {
			if !e.Denied {
				continue
			}
			a := e.access()
			n += a.Count
			if id == "" || a.Last.After(latest.Last) || a.Last.Equal(latest.Last) && who+a.Right < id+latest.Right {
				id, latest = who, a
			}
		}
	}
	return n, id, latest
}

func (l *accessLog) forget(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.addons[id]; ok {
		delete(l.addons, id)
		l.dirty = true
	}
}

// load reads the history back, keeping only the add-ons installed.
func (l *accessLog) load(installed func(id string) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.Stat(l.path)
	// Well past the bound flush holds it to, it is not the daemon's own writing.
	if err != nil || f.Size() > 4*accessFileBytes {
		return
	}
	b, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	got := map[string][]*accessEntry{}
	if err := json.Unmarshal(b, &got); err != nil {
		slog.Warn("addons: the access history does not read; it starts again", "err", err)
		return
	}
	for id, list := range got {
		if installed(id) {
			l.addons[id] = slices.DeleteFunc(list, func(e *accessEntry) bool { return e == nil })
		}
	}
	l.pruneLocked(l.today())
}

// flush writes the history when it changed, at most every accessWriteEvery unless now is true.
func (l *accessLog) flush(now bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.dirty || !now && l.now().Sub(l.written) < accessWriteEvery {
		return
	}
	l.pruneLocked(l.today())
	b, err := json.Marshal(l.addons)
	for err == nil && len(b) > accessFileBytes && l.shrinkLocked() {
		b, err = json.Marshal(l.addons)
	}
	if err == nil {
		err = writeWhole(l.path, b, 0o600)
	}
	l.written = l.now()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("addons: the access history could not be written", "err", err)
		}
		return
	}
	l.dirty = false
}

// Access notes that add-on id used a right, or was refused it (the add-on API's requests and events).
// Only refusals are kept of the ordinary rights.
func (m *Manager) Access(id, right string, kind serve.AccessKind) {
	if kind != serve.AccessDenied && OrdinaryCapability(right) {
		return
	}
	m.mu.Lock()
	_, installed := m.addons[id]
	m.mu.Unlock()
	if installed {
		m.history.add(id, right, "", kind == serve.AccessDenied, kind == serve.AccessOngoing, 1)
	}
}

// Blocked notes that the device did not connect for add-on id to an address it asked for: the network
// right it lacks, and the address when one is known (serve.Server.Blocked).
func (m *Manager) Blocked(id, right, target string) {
	m.mu.Lock()
	_, installed := m.addons[id]
	m.mu.Unlock()
	if installed {
		m.history.add(id, right, target, true, false, 1)
	}
}

// History is an installed add-on's access history of the last seven days.
func (m *Manager) History(id string) []Access { return m.history.of(id) }

// Refused is how often add-ons were refused something in the last seven days, and the latest refusal.
func (m *Manager) Refused() (n uint64, id string, latest Access) { return m.history.refused() }
