package crashreport

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// What is read out of the text a crash leaves: the Go runtime's, an add-on's, the kernel's.

var (
	goSignal = regexp.MustCompile(`^(SIG[A-Z]+): `)
	// goFrame is a frame's source line under its function.
	goFrame = regexp.MustCompile(`^\t(\S+\.go:\d+)`)
)

// goCrash reads what the Go runtime writes as it dies; kind is "" when text holds no such thing.
func goCrash(text string) (kind, reason, where string) {
	lines := strings.Split(text, "\n")
	start := -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "panic: "):
			kind, reason = KindPanic, l
		case strings.HasPrefix(l, "fatal error: "):
			kind, reason = KindFatal, l
			if strings.Contains(l, "out of memory") {
				kind = KindOOM
			}
		case goSignal.MatchString(l):
			kind, reason = KindSignal, "signal "+goSignal.FindStringSubmatch(l)[1]
		default:
			continue
		}
		start = i
		break
	}
	if start < 0 {
		return "", "", ""
	}
	// A signal comes from outside, so where each goroutine happened to be says nothing about it: it is
	// counted by its name alone.
	if kind == KindSignal {
		return kind, reason, ""
	}
	return kind, reason, goWhere(lines[start:])
}

// goWhere is the first frame that is not the runtime's or the reporting's own: the function, and the
// file and line.
func goWhere(lines []string) string {
	for i := 0; i+1 < len(lines); i++ {
		fn := lines[i]
		m := goFrame.FindStringSubmatch(lines[i+1])
		if m == nil || fn == "" || strings.HasPrefix(fn, "\t") {
			continue
		}
		fn = strings.TrimPrefix(fn, "created by ")
		if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "runtime/") ||
			strings.HasPrefix(fn, "panic(") || strings.Contains(fn, "/lib/safe.") {
			continue
		}
		if j := strings.LastIndex(fn, "("); j > 0 {
			fn = fn[:j]
		}
		return path.Base(fn) + " " + path.Base(m[1])
	}
	return ""
}

// kernelFault is what a kernel prints when it dies or is about to. "ramoops" has "oops" in it and
// "DEBUG: " has "BUG: ", so those two are matched as words; "Watchdog enabled" is no fault.
var kernelFault = regexp.MustCompile(`Unable to handle kernel|Internal error:|(?:^|[^A-Za-z])BUG: |kernel BUG at|hard LOCKUP|soft lockup|detected stall|Kernel panic|(?:^|[^A-Za-z])Oops[:#]`)

// restarting is the last thing a kernel says when it restarts because it was asked to.
const restarting = "reboot: Restarting system"

// cleanRestart is whether a console record is of a restart with nothing wrong: no fault anywhere in it
// and the restart at its end. boot.sh has the same rule (t5_clean_restart).
func cleanRestart(console string) bool {
	if kernelFault.MatchString(console) {
		return false
	}
	lines := strings.Split(strings.TrimRight(console, "\n"), "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	return strings.Contains(strings.Join(lines, "\n"), restarting)
}

var (
	kernelStamp = regexp.MustCompile(`^(?:<\d+>)?\[[^\]]*\]\s*(?:\(\d+\)\[[^\]]*\])?\s*`)
	kernelPC    = regexp.MustCompile(`(?:PC is at |pc : (?:\[<[0-9a-f]+>\] )?)([A-Za-z_][A-Za-z0-9_.]*)`)
)

// kernelCrash is the reason and the place in a kernel's record of its fault.
func kernelCrash(text string) (reason, where string) {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "Kernel panic") {
			reason = kernelStamp.ReplaceAllString(l, "")
			break
		}
		if reason == "" && kernelFault.MatchString(l) {
			reason = kernelStamp.ReplaceAllString(l, "")
		}
	}
	if m := kernelPC.FindStringSubmatch(text); m != nil {
		where = m[1]
	}
	if reason == "" {
		reason = "kernel crash record"
	}
	return reason, where
}

// oomKilled is whether the kernel's messages say it killed process pid for want of memory.
func oomKilled(dmesg string, pid int) bool {
	if pid <= 0 {
		return false
	}
	return regexp.MustCompile(`Kill(?:ed)? process ` + strconv.Itoa(pid) + `\b`).MatchString(dmesg)
}

// AddonExit is the incident for an add-on's program that ended on its own with an error. status is
// how it ended, as os/exec says it; log is the end of its log, dmesg the kernel's messages.
func AddonExit(id, version, status string, pid int, log []string, dmesg string) Incident {
	in := Incident{Part: "addon-" + id, Kind: KindExit, Reason: status, Version: version, Log: log}
	if strings.HasPrefix(status, "signal: ") {
		in.Kind = KindSignal
	}
	// An add-on written in Go says where it died; its log may hold an earlier run's death too, so
	// only what follows its latest start is read.
	from := 0
	for i, l := range log {
		if strings.HasPrefix(l, "[techo5] started ") {
			from = i
		}
	}
	tail := strings.Join(log[from:], "\n")
	if kind, reason, where := goCrash(tail); kind != "" {
		in.Kind, in.Reason, in.Where = kind, reason+" ("+status+")", where
		if i := strings.Index(tail, strings.SplitN(reason, " (", 2)[0]); kind != KindSignal && i >= 0 {
			in.Stack = tail[i:]
		}
	}
	if oomKilled(dmesg, pid) {
		in.Kind, in.Reason, in.Where = KindOOM, "out of memory ("+status+")", ""
		in.Kernel = dmesg
	}
	return in
}

// Recovered is the incident for a panic a goroutine was saved from (lib/safe).
func Recovered(version, in, value string, stack []byte) Incident {
	return Incident{Part: "techo5", Kind: KindPanic, Version: version,
		Reason: "panic in " + in + " (recovered): " + value,
		Where:  goWhere(strings.Split(string(stack), "\n")), Stack: string(stack)}
}
