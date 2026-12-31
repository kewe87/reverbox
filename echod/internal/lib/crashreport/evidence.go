package crashreport

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Finding out, as the daemon starts, what ended the run before it. Begin only reads and sets the
// evidence aside (pending), so it is quick and needs nothing of the daemon; Collect makes the reports
// of it once the daemon knows what is private (Store.Scrubber).
//
// A daemon that keeps dying before Collect leaves the evidence waiting, a bounded number of starts'
// worth, for the first start that gets far enough, on this slot or the other.

const (
	liveFile    = ".live"  // where the Go runtime writes as this process dies
	stateFile   = ".state" // what was running
	hangFile    = ".hang"  // the hang watch's note
	pendingDir  = ".pending"
	maxPending  = 5
	maxEvidence = 256 << 10

	// startMark is the line techo5-run writes to the log before each run.
	startMark = "techo5-run: starting"
)

// SlotState is the slot the device booted and what the store says of the other one.
type SlotState struct {
	Booted  string `json:"booted"`
	Other   string `json:"other"`
	State   string `json:"state"`
	Release string `json:"release"`
}

// Env is what Begin is told about this start.
type Env struct {
	Dir        string
	LogPath    string
	BootLog    string
	Version    string
	PID        int
	BootID     string
	BootReason string // lib/bootreason's, or ""
	Uptime     time.Duration
	Slot       func() (SlotState, bool) // nil or false where there are no slots
	Dmesg      func() string
}

// state is what a run leaves behind to say it was there.
type state struct {
	Running bool       `json:"running"`
	Boot    string     `json:"boot"`
	PID     int        `json:"pid"`
	Version string     `json:"version"`
	Slot    *SlotState `json:"slot,omitempty"`
}

// Tracker is this run's mark.
type Tracker struct {
	env Env
	now state
}

// Begin sets aside what the run before left, marks this one as running and returns the file the
// runtime should write a crash to (runtime/debug.SetCrashOutput); nil where it cannot be opened.
// Errors are not returned: a start is never held up by this.
func Begin(env Env) (*Tracker, *os.File) {
	t := &Tracker{env: env, now: state{Running: true, Boot: env.BootID, PID: env.PID, Version: env.Version}}
	if err := os.MkdirAll(env.Dir, 0o700); err != nil {
		return t, nil
	}
	if env.Slot != nil {
		if s, ok := env.Slot(); ok {
			t.now.Slot = &s
		}
	}

	var prev state
	had := false
	if b, err := os.ReadFile(filepath.Join(env.Dir, stateFile)); err == nil {
		had = json.Unmarshal(b, &prev) == nil
	}
	crash := string(readEnd(filepath.Join(env.Dir, liveFile), maxEvidence, true))
	hang := strings.TrimSpace(string(readEnd(filepath.Join(env.Dir, hangFile), maxEvidence, true)))

	found, records, unfinished := kernelRecords(env, prev)
	if in, ok := daemonCrash(env, had, prev, crash, hang, unfinished, len(found) > 0); ok {
		found = append(found, in)
	}
	if in, ok := fallback(env, had, prev, t.now.Slot); ok {
		found = append(found, in)
	}

	saved := len(found) == 0 || addPending(env.Dir, found) == nil
	if saved {
		for _, path := range records {
			_ = os.Remove(path)
		}
		_ = os.Remove(filepath.Join(env.Dir, hangFile))
	}
	t.write()

	// Kept where it could not be set aside; an empty one is opened without a write.
	f, err := os.OpenFile(filepath.Join(env.Dir, liveFile), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return t, nil
	}
	if saved && crash != "" {
		_ = f.Truncate(0)
	}
	return t, f
}

// Stop marks the run as ended on purpose, or with err as ended by it.
func (t *Tracker) Stop(err error) {
	if err != nil {
		_ = addPending(t.env.Dir, []Incident{{Part: "techo5", Kind: KindError, Version: t.env.Version,
			Reason: "stopped with an error: " + err.Error(), Log: tailLines(t.env.LogPath, maxLines),
			Boot: t.env.BootID, Up: t.env.Uptime}})
	}
	t.Expected()
}

// Expected marks the end that is coming as one on purpose: the daemon restarting the device itself.
func (t *Tracker) Expected() {
	t.now.Running = false
	t.write()
}

func (t *Tracker) write() {
	if b, err := json.Marshal(t.now); err == nil {
		_ = writeFile(filepath.Join(t.env.Dir, stateFile), b)
	}
}

// HangNote is the hang watch saying, before it ends the daemon or the board, that it does and why.
func HangNote(dir, what string) {
	if _, err := os.Stat(dir); err != nil {
		return
	}
	_ = writeFile(filepath.Join(dir, hangFile), []byte(what+"\n"))
}

// daemonCrash is what ended the run before this one, if it was not meant to end.
func daemonCrash(env Env, had bool, prev state, crash, hang, unfinished string, kernelFound bool) (Incident, bool) {
	running := had && prev.Running
	sameBoot := had && prev.Boot == env.BootID
	in := Incident{Part: "techo5", Version: prev.Version, Boot: env.BootID, Up: env.Uptime, Stack: crash}
	if !sameBoot {
		in.Up = 0 // before this boot's start
	}
	kind, reason, where := goCrash(crash)

	switch {
	case hang != "":
		in.Kind, in.Reason, in.Where = KindWatchdog, "the hang watch ended it: "+hang, "hang-watch"
	case kind != "":
		in.Kind, in.Reason, in.Where = kind, reason, where
	case !running:
		return Incident{}, false
	case sameBoot:
		var dmesg string
		if env.Dmesg != nil {
			dmesg = env.Dmesg()
		}
		if oomKilled(dmesg, prev.PID) {
			in.Kind, in.Reason, in.Where, in.Kernel = KindOOM, "out of memory: the kernel killed it", "oom", dmesg
		} else {
			in.Kind, in.Reason, in.Where = KindKilled, "ended without a trace (killed by a signal, or stopped hard)", "killed"
			in.Kernel = dmesg
		}
	case env.BootReason == "watchdog":
		in.Kind, in.Where = KindWatchdog, "hardware-watchdog"
		in.Reason = "the device was restarted by its watchdog while the daemon ran"
		in.Kernel = unfinished
	case env.BootReason == "panic" && !kernelFound:
		in.Part, in.Kind, in.Where = "kernel", KindKernel, "no-record"
		in.Reason = "the kernel panicked; no record of it was kept"
	default:
		// A power cut, or a restart that was asked for.
		return Incident{}, false
	}
	in.Log = lastRun(env.LogPath, maxLines)
	return in, true
}

// fallback is the device having gone back to the other slot without being asked to: that slot is bad
// now and was not when this was last looked at.
func fallback(env Env, had bool, prev state, now *SlotState) (Incident, bool) {
	if !had || prev.Slot == nil || now == nil || prev.Boot == env.BootID || *prev.Slot == *now {
		return Incident{}, false
	}
	if now.State != "bad" && now.State != "trial 0" {
		return Incident{}, false
	}
	// A rollback somebody asked for restarts as an update or a restart.
	if env.BootReason == "update" || env.BootReason == "restart" {
		return Incident{}, false
	}
	return Incident{Part: "system", Kind: KindFallback, Version: env.Version, Boot: env.BootID, Up: env.Uptime,
		Reason: fmt.Sprintf("fell back to slot %s: slot %s (%s) is %s; boot reason %s",
			now.Booted, now.Other, now.Release, now.State, env.BootReason),
		Where: now.Other + " " + now.Release, Log: tailLines(env.BootLog, maxLines)}, true
}

var (
	// numbered is a record as boot.sh copies it: <count>-<boot id of the boot that copied it>-<name>.
	numbered = regexp.MustCompile(`^(\d{5})-([0-9a-f]*)-(.+)$`)
	// dated is one named by the time it was copied, as the Echo 2nd gen's boot.sh does (and the Shows' did
	// before they were counted), with MediaTek's RAM console, last_kmsg, where a kernel has no pstore.
	dated = regexp.MustCompile(`^(\d{8}-\d{6})-(?:\d+-)?((?:console|dmesg|pmsg)-.+|last_kmsg)$`)
)

// kernelRecords reads what boot.sh copied out of pstore: the incidents in it, the files that are done
// with, and the console of the restart before this boot where it ends neither cleanly nor in a fault.
func kernelRecords(env Env, prev state) (found []Incident, files []string, unfinished string) {
	entries, err := os.ReadDir(env.Dir)
	if err != nil {
		return nil, nil, ""
	}
	type record struct{ dmesg, console, boot string }
	groups := map[string]*record{}
	var keys []string
	for _, e := range entries {
		m := numbered.FindStringSubmatch(e.Name())
		key, boot, name := "", "", ""
		if m != nil {
			key, boot, name = m[1], m[2], m[3]
		} else if m = dated.FindStringSubmatch(e.Name()); m != nil {
			key, name = m[1], m[2]
		} else {
			continue
		}
		if !e.Type().IsRegular() {
			continue
		}
		path := filepath.Join(env.Dir, e.Name())
		files = append(files, path)
		g := groups[key]
		if g == nil {
			g = &record{boot: boot}
			groups[key], keys = g, append(keys, key)
		}
		switch text := string(readEnd(path, maxEvidence, false)); {
		case strings.HasPrefix(name, "dmesg-"):
			g.dmesg += text
		case strings.HasPrefix(name, "console-"), name == "last_kmsg":
			g.console += text
		}
	}
	slices.Sort(keys)
	// A record that names no boot is of the restart that led here where the daemon last ran in another
	// boot: what there was before that, its earlier starts have been through.
	rebooted := prev.Boot != "" && prev.Boot != env.BootID
	for _, key := range keys {
		g := groups[key]
		current := g.boot == "" && rebooted || g.boot != "" && strings.HasPrefix(env.BootID, g.boot)
		text := g.dmesg
		if text == "" {
			if !kernelFault.MatchString(g.console) {
				if current && g.console != "" && !cleanRestart(g.console) {
					unfinished = g.console
				}
				continue
			}
			text = g.console // a fault the kernel carried on from
		}
		in := Incident{Part: "kernel", Kind: KindKernel, Stack: fromFault(text), Kernel: g.console, Boot: "earlier"}
		in.Reason, in.Where = kernelCrash(text)
		if current {
			in.Boot, in.Version = env.BootID, prev.Version
		}
		found = append(found, in)
	}
	return found, files, unfinished
}

// fromFault is the kernel's text from a little before its first fault.
func fromFault(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if kernelFault.MatchString(l) {
			return strings.Join(lines[max(0, i-5):], "\n")
		}
	}
	return ""
}

// addPending sets incidents aside, keeping the newest maxPending starts' worth.
func addPending(dir string, list []Incident) error {
	p := filepath.Join(dir, pendingDir)
	if err := os.MkdirAll(p, 0o700); err != nil {
		return err
	}
	// Cleaned before it is written here too, with what can be told without knowing the device; the
	// report is cleaned again with the names it knows.
	clean := func(s string) string { return Scrub(nil, s) }
	for i := range list {
		in := &list[i]
		in.Reason, in.Stack, in.Kernel = clean(in.Reason), clean(in.Stack), clean(in.Kernel)
		if len(in.Log) > 0 {
			in.Log = strings.Split(clean(strings.Join(in.Log, "\n")), "\n")
		}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	// The names keep the order where the clock does not: a count.
	next := 1
	names := pending(dir)
	if len(names) > 0 {
		_, _ = fmt.Sscanf(names[len(names)-1], "%d", &next)
		next++
	}
	if err := writeFile(filepath.Join(p, fmt.Sprintf("%09d.json", next)), b); err != nil {
		return err
	}
	names = pending(dir)
	for len(names) > maxPending {
		_ = os.Remove(filepath.Join(p, names[0]))
		names = names[1:]
	}
	return nil
}

func pending(dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, pendingDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	return out // ReadDir sorts
}

// Collect makes the reports of what Begin set aside, and returns how many crashes that was. What cannot
// be written stays for the next time.
func (s *Store) Collect() (n int) {
	for _, name := range pending(s.Dir) {
		path := filepath.Join(s.Dir, pendingDir, name)
		var list []Incident
		if err := json.Unmarshal(readEnd(path, 8<<20, true), &list); err != nil {
			_ = os.Remove(path)
			continue
		}
		ok := true
		for _, in := range list {
			if in.Memory == "" {
				in.Memory = Memory(s.Dir)
			}
			if _, err := s.Add(in); err != nil {
				ok = false
				break
			}
			n++
		}
		if ok {
			_ = os.Remove(path)
		}
	}
	return n
}

// readEnd is the last n bytes of the regular file at path, from a whole line on unless it is read
// whole; nil for anything else.
func readEnd(path string, n int64, whole bool) []byte {
	if li, err := os.Lstat(path); err != nil || !li.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	from := max(info.Size()-n, 0)
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, n))
	if err != nil {
		return nil
	}
	if from > 0 && !whole {
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b
}

func logLines(path string) []string {
	b := readEnd(path, maxEvidence, false)
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func tailLines(path string, n int) []string {
	lines := logLines(path)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// lastRun is the last n lines the run before this one logged, up to where its crash begins: the crash
// itself is in the report's stack, and would push everything that led to it out.
func lastRun(path string, n int) []string {
	lines := logLines(path)
	mark := func(before int) int {
		for i := before - 1; i >= 0; i-- {
			if strings.HasPrefix(lines[i], startMark) {
				return i
			}
		}
		return -1
	}
	end := mark(len(lines)) // this run's own start
	if end < 0 {
		end = len(lines) // a device whose start script writes no such line
	}
	for i := max(mark(end), 0); i < end; i++ {
		if kind, _, _ := goCrash(lines[i]); kind != "" {
			end = i
			break
		}
	}
	out := lines[:end]
	if len(out) < n { // the log was moved aside a moment ago
		out = append(logLines(path+".1"), out...)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return slices.Clone(out)
}
