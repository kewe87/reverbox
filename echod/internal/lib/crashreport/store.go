// Package crashreport keeps one readable report for every crash: which part, why, where, what it
// logged last. The same crash is counted rather than written again, the folder is bounded in number
// and size, and a report goes a week after its crash happened last.
//
// Nothing here may make matters worse: every write can fail (a full disk) and is then given up, a
// report is put in place whole or not at all, and nothing waits on any of it.
package crashreport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Where the reports are on the Linux images, and their limits.
const (
	Dir        = "/data/techo5-linux/crash"
	MaxReports = 20
	MaxBytes   = 5 << 20
	MaxAge     = 7 * 24 * time.Hour
)

const (
	reportFile = "report.txt"
	metaFile   = "meta.json"

	// newPrefix is a report being written, not yet one.
	newPrefix = ".new-"
	// undated starts the name of a report written before the clock was set.
	undated = "undated-"

	// The most of each part of a report, so that one is never larger than a quarter of a megabyte.
	maxStack  = 96 << 10
	maxKernel = 32 << 10
	maxLines  = 200
	maxLine   = 500
	maxReason = 200

	// keptTimes is how many of a crash's times are remembered for counting the last week.
	keptTimes = 64
	// quiet is how soon the same crash is only counted in memory: a fault that repeats by the second
	// must not write the flash by the second.
	quiet = time.Minute
)

// minSane is before any release this code is in: a clock reading earlier is not set.
var minSane = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Incident is one crash as it was found.
type Incident struct {
	Part    string // "techo5", "addon-<id>", "kernel", "system"
	Kind    string // the Kind constants
	Reason  string // one line
	Where   string // the place in the code, which with Part and Kind says whether it is the same crash
	Version string
	Stack   string
	Log     []string
	Memory  string
	Kernel  string

	// Boot and Up say when it was found, for dating it once the clock is set. Empty Boot is now.
	Boot string
	Up   time.Duration
}

// The kinds of crash.
const (
	KindPanic    = "panic"
	KindFatal    = "fatal"
	KindSignal   = "signal"
	KindOOM      = "oom"
	KindWatchdog = "watchdog"
	KindKilled   = "killed"
	KindExit     = "exit"
	KindError    = "error"
	KindKernel   = "kernel"
	KindFallback = "fallback"
)

// Seen is one time a crash happened: its time, or zero while the clock was not set, with the boot and
// the time since it started to work the time out from later.
type Seen struct {
	T    int64         `json:"t,omitempty"`
	Boot string        `json:"boot,omitempty"`
	Up   time.Duration `json:"up,omitempty"`
}

// Meta is what is known about a report besides its text.
type Meta struct {
	Part    string `json:"part"`
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Sig     string `json:"sig"`
	Version string `json:"version,omitempty"`
	Count   int    `json:"count"`
	Seq     uint64 `json:"seq"` // the order of the latest time, which holds where the clock does not
	Times   []Seen `json:"times"`
}

// Report is one report in the folder.
type Report struct {
	Name string
	Meta
}

// Store is the folder of reports.
type Store struct {
	Dir    string
	Boot   string
	Now    func() time.Time
	Synced func() bool // whether the clock has been set
	Uptime func() time.Duration
	// Scrubber makes the function that takes the private parts out of one report's text.
	Scrubber func() func(string) string

	mu    sync.Mutex
	held  map[string]*held // the crashes written a moment ago, by signature
	ticks func() time.Time // for held; a test's
}

type held struct {
	wrote time.Time
	more  []Seen
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// Add records a crash. isNew says a report was written for it rather than counted.
func (s *Store) Add(in Incident) (isNew bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sig := signature(in)
	seen := Seen{Boot: in.Boot, Up: in.Up}
	if seen.Boot == "" {
		seen.Boot, seen.Up = s.Boot, s.Uptime()
	}
	s.date(&seen)

	if h := s.held[sig]; h != nil && s.tick().Sub(h.wrote) < quiet {
		h.more = append(h.more, seen)
		return false, nil
	}

	list := s.list()
	var next uint64 = 1
	for _, r := range list {
		next = max(next, r.Seq+1)
	}
	for _, r := range list {
		if r.Sig == sig {
			m := r.Meta
			count(&m, append(s.take(sig), seen))
			m.Seq = next
			s.hold(sig)
			return false, s.writeMeta(filepath.Join(s.Dir, r.Name), m)
		}
	}

	scrub := func(v string) string { return v }
	if s.Scrubber != nil {
		scrub = s.Scrubber()
	}
	m := Meta{Part: in.Part, Kind: in.Kind, Reason: clip(scrub(oneLine(in.Reason)), maxReason), Sig: sig,
		Version: in.Version, Seq: next}
	count(&m, []Seen{seen})

	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return false, err
	}
	tmp, err := os.MkdirTemp(s.Dir, newPrefix)
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp) // nothing once it has been renamed
	if err := writeFile(filepath.Join(tmp, reportFile), []byte(scrub(s.text(in, seen)))); err != nil {
		return false, err
	}
	if err := s.writeMeta(tmp, m); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, s.free(s.name(m, seen))); err != nil {
		return false, err
	}
	s.hold(sig)
	s.trim()
	return true, nil
}

// Sweep dates what was written before the clock was set, puts down the counts held back, deletes what
// is older than MaxAge once the clock is set, and holds the folder to its limits.
func (s *Store) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A report cut off while it was being written.
	if entries, err := os.ReadDir(s.Dir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), newPrefix) {
				_ = os.RemoveAll(filepath.Join(s.Dir, e.Name()))
			}
		}
	}

	synced := s.Synced()
	for _, r := range s.list() {
		m, changed := r.Meta, false
		path := filepath.Join(s.Dir, r.Name)
		if h := s.held[m.Sig]; h != nil && len(h.more) > 0 {
			count(&m, s.take(m.Sig))
			changed = true
		}
		if synced {
			for i := range m.Times {
				if was := m.Times[i].T; s.date(&m.Times[i]) && m.Times[i].T != was {
					changed = true
				}
			}
			latest := int64(0)
			for _, t := range m.Times {
				latest = max(latest, t.T)
			}
			if latest != 0 && s.Now().Sub(time.Unix(latest, 0)) > MaxAge {
				_ = os.RemoveAll(path)
				delete(s.held, m.Sig)
				continue
			}
		}
		if changed && s.writeMeta(path, m) != nil {
			continue
		}
		if synced && strings.HasPrefix(r.Name, undated) && len(m.Times) > 0 && m.Times[0].T != 0 {
			_ = os.Rename(path, s.free(s.name(m, m.Times[0])))
		}
	}
	s.trim()
}

// List is the reports, the latest crash first.
func (s *Store) List() []Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.list()
	slices.Reverse(out)
	// With what is counted and not yet written down.
	for i := range out {
		if h := s.held[out[i].Sig]; h != nil {
			count(&out[i].Meta, h.more)
		}
	}
	return out
}

// Recent is how often something has crashed in the last MaxAge, and the latest report; nil where there
// is none. A time the clock was not set for is from this run or the one before, and counts.
func (s *Store) Recent() (n int, latest *Report) {
	for _, r := range s.List() {
		in := 0
		for _, t := range r.Times {
			if t.T == 0 || !s.Synced() || s.Now().Sub(time.Unix(t.T, 0)) <= MaxAge {
				in++
			}
		}
		if in > 0 && latest == nil {
			latest = &r
		}
		n += in
	}
	return n, latest
}

// Read is the reports in dir, the latest crash first, for the diagnostics.
func Read(dir string) []Report {
	s := &Store{Dir: dir}
	return s.List()
}

// Text is the report's own text.
func Text(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name, reportFile))
	if err != nil {
		return ""
	}
	return string(b)
}

// list is the reports, the oldest crash first. A folder without a readable meta is not one of them.
func (s *Store) list() []Report {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil
	}
	var out []Report
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.Dir, e.Name(), metaFile))
		if err != nil {
			continue
		}
		var m Meta
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		out = append(out, Report{Name: e.Name(), Meta: m})
	}
	slices.SortFunc(out, func(a, b Report) int {
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// trim deletes the reports longest unseen until there are no more than MaxReports, in MaxBytes. A
// report folder whose meta cannot be read counts against nothing and is removed.
func (s *Store) trim() {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	list := s.list()
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") &&
			!slices.ContainsFunc(list, func(r Report) bool { return r.Name == e.Name() }) {
			_ = os.RemoveAll(filepath.Join(s.Dir, e.Name()))
		}
	}
	sizes := make([]int64, len(list))
	var total int64
	for i, r := range list {
		sizes[i] = size(filepath.Join(s.Dir, r.Name))
		total += sizes[i]
	}
	for i := 0; i < len(list) && (len(list)-i > MaxReports || total > MaxBytes); i++ {
		_ = os.RemoveAll(filepath.Join(s.Dir, list[i].Name))
		delete(s.held, list[i].Sig)
		total -= sizes[i]
	}
}

func size(dir string) (n int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
	}
	return n
}

// date works out a time the clock was not set for, or set wrongly, once it is set. It reports whether
// the clock is set, which is when T can be believed.
func (s *Store) date(t *Seen) bool {
	if !s.Synced() {
		return false
	}
	now := s.Now()
	if t.T != 0 && t.T >= minSane.Unix() && t.T <= now.Add(48*time.Hour).Unix() {
		return true
	}
	at := now
	if t.Boot == s.Boot {
		at = now.Add(t.Up - s.Uptime())
	}
	// Of an earlier boot and never dated: its time is not known, and it ages from now.
	t.T = at.Unix()
	return true
}

func (s *Store) tick() time.Time {
	if s.ticks != nil {
		return s.ticks()
	}
	return time.Now() // monotonic: a clock being set does not move it
}

func (s *Store) hold(sig string) {
	if s.held == nil {
		s.held = map[string]*held{}
	}
	s.held[sig] = &held{wrote: s.tick()}
}

// take is the times held back for sig.
func (s *Store) take(sig string) []Seen {
	h := s.held[sig]
	if h == nil {
		return nil
	}
	more := h.more
	h.more = nil
	return more
}

func count(m *Meta, more []Seen) {
	m.Count += len(more)
	m.Times = append(m.Times, more...)
	if len(m.Times) > keptTimes {
		m.Times = m.Times[len(m.Times)-keptTimes:]
	}
}

func (s *Store) writeMeta(dir string, m Meta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, metaFile), b)
}

// name is the report's folder: <date>-<part>.
func (s *Store) name(m Meta, first Seen) string {
	part := unsafeName.ReplaceAllString(m.Part, "_")
	if first.T == 0 {
		return fmt.Sprintf("%s%06d-%s", undated, m.Seq, part)
	}
	return time.Unix(first.T, 0).Format("20060102-150405") + "-" + part
}

// free is name in the folder, or name-2 and so on where it is taken.
func (s *Store) free(name string) string {
	path := filepath.Join(s.Dir, name)
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); err != nil {
			return path
		}
		path = filepath.Join(s.Dir, fmt.Sprintf("%s-%d", name, i))
	}
}

func (s *Store) text(in Incident, seen Seen) string {
	var b strings.Builder
	when := fmt.Sprintf("unknown (the clock was not set), %d s after a start", int(seen.Up.Seconds()))
	if seen.T != 0 {
		when = time.Unix(seen.T, 0).Format("2006-01-02 15:04:05 -07:00") + " (found)"
	}
	fmt.Fprintf(&b, "TECHO5 crash report\ntime: %s\nversion: %s\npart: %s\nreason: %s\n",
		when, in.Version, in.Part, oneLine(in.Reason))
	if in.Where != "" {
		fmt.Fprintf(&b, "where: %s\n", in.Where)
	}
	section := func(title, body string) {
		if body = strings.TrimRight(body, "\n"); body != "" {
			fmt.Fprintf(&b, "\n=== %s ===\n%s\n", title, body)
		}
	}
	stack := in.Stack
	if len(stack) > maxStack { // the crash is at the top
		stack = stack[:maxStack] + "\n(cut)"
	}
	section("stack", stack)
	lines := in.Log
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	clipped := make([]string, len(lines))
	for i, l := range lines {
		clipped[i] = clip(l, maxLine)
	}
	section("the part's last log lines", strings.Join(clipped, "\n"))
	section("memory (when the report was written)", in.Memory)
	kernel := in.Kernel
	if len(kernel) > maxKernel { // and here at the end
		kernel = "(cut)\n" + kernel[len(kernel)-maxKernel:]
	}
	section("kernel messages", kernel)
	return b.String()
}

// volatile is what differs between two tellings of one reason: numbers and addresses.
var volatile = regexp.MustCompile(`0x[0-9a-fA-F]+|\d+`)

func signature(in Incident) string {
	at := in.Where
	if at == "" {
		at = volatile.ReplaceAllString(in.Reason, "N")
	}
	sum := sha256.Sum256([]byte(in.Part + "\x00" + in.Kind + "\x00" + at))
	return hex.EncodeToString(sum[:8])
}

// writeFile puts b at path whole or not at all, readable by root alone.
func writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
