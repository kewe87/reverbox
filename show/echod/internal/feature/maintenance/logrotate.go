package maintenance

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// The daemon's log and the part moved aside hold at most 5 MB and a week. The log is moved aside when it
// is over logLimit, half of that, or was begun logTurn ago; techo5-run looks at its size only as the
// daemon starts, and one that runs for months never does. The Dots' techo5-logs empties theirs well before
// this.
const (
	logLimit = 2_500_000
	logTurn  = 84 * time.Hour
	logKeep  = 7 * 24 * time.Hour
)

// ntpSet is there once the clock is set; before that no age can be told. A variable, for tests.
var ntpSet = "/run/techo5/ntp-set"

// moveLogAside starts the log at path again once it is over limit: what there is becomes path.1, in place of
// the last one, and fds, the daemon's output and errors, go on in a new file. It is renamed, not copied, so
// it costs no writes. Only the fds that are that very file are moved: under Fire OS or in the Panel's app
// they are something else, and nothing happens. The helpers that run on write through the daemon
// (lib/helperlog), so they move with it.
func moveLogAside(path string, limit int64, fds ...int) (bool, error) {
	var log unix.Stat_t
	if err := unix.Lstat(path, &log); err != nil || log.Mode&unix.S_IFMT != unix.S_IFREG || log.Size <= limit {
		return false, nil
	}
	var ours []int
	for _, fd := range fds {
		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil && st.Dev == log.Dev && st.Ino == log.Ino {
			ours = append(ours, fd)
		}
	}
	if len(ours) == 0 {
		return false, nil
	}
	if err := os.Rename(path, path+".1"); err != nil {
		return false, err
	}
	// Root's alone, as techo5-run makes it: it names networks, addresses and devices.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		_ = os.Rename(path+".1", path)
		return false, err
	}
	defer f.Close()
	for _, fd := range ours {
		if err := unix.Dup3(int(f.Fd()), fd, 0); err != nil {
			return false, err
		}
	}
	return true, nil
}

// limitLog holds the daemon's own log to its size and age.
func limitLog() {
	now := time.Time{}
	if _, err := os.Stat(ntpSet); err == nil {
		now = time.Now()
	}
	switch moved, err := keepLog(layout.LogPath, now, unix.Stdout, unix.Stderr); {
	case err != nil:
		slog.Warn("the log could not be moved aside", "err", err)
	case moved:
		slog.Info("the log was over its limit; the older part is kept beside it", "file", layout.LogPath+".1")
	}
}

// keepLog moves the log aside for its size or its age, and deletes what has grown older than logKeep.
// When the log was begun is kept in path.since. A zero now is a clock not set, which moves nothing for
// its age and deletes nothing.
func keepLog(path string, now time.Time, fds ...int) (bool, error) {
	mark := path + ".since"
	var age time.Duration
	begun := false
	if !now.IsZero() {
		b, _ := os.ReadFile(mark)
		at, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		age = now.Sub(time.Unix(at, 0))
		begun = err == nil && age >= -48*time.Hour
		if !begun {
			_ = os.WriteFile(mark, []byte(strconv.FormatInt(now.Unix(), 10)+"\n"), 0o600)
		}
	}
	limit := int64(logLimit)
	if begun && age >= logTurn {
		limit = 0
	}
	moved, err := moveLogAside(path, limit, fds...)
	if !moved || err != nil || now.IsZero() {
		return moved, err
	}
	_ = os.WriteFile(mark, []byte(strconv.FormatInt(now.Unix(), 10)+"\n"), 0o600)
	// The device was off, or the clock moved on: what was moved aside is over a week old already.
	if begun && age >= logKeep {
		_ = os.Remove(path + ".1")
	}
	return true, nil
}
