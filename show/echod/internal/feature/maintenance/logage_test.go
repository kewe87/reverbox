package maintenance

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// The log and the part beside it keep no more than a week, and nothing is aged by a clock not set.
func TestLogKeepsAWeek(t *testing.T) {
	path := filepath.Join(t.TempDir(), "techo5.log")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fd := int(f.Fd())
	day := 24 * time.Hour
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	keep := func(at time.Time) bool {
		t.Helper()
		moved, err := keepLog(path, at, fd)
		if err != nil {
			t.Fatal(err)
		}
		return moved
	}
	here := func(p string) bool { _, err := os.Stat(p); return err == nil }

	f.WriteString("day 0\n")
	if keep(time.Time{}) || here(path+".since") {
		t.Fatal("a clock not set moved or marked the log")
	}
	if keep(now) || keep(now.Add(3*day)) {
		t.Fatal("moved too soon")
	}
	if keep(time.Time{}) {
		t.Fatal("a clock not set moved the log")
	}
	if !keep(now.Add(4*day)) || !here(path+".1") {
		t.Fatal("not moved at three and a half days")
	}
	// Off for a fortnight: what is moved aside is too old to keep.
	f.WriteString("day 4\n")
	if !keep(now.Add(18*day)) || here(path+".1") {
		t.Fatal("a log older than a week is kept")
	}
	if b, _ := os.ReadFile(path + ".since"); string(b) != strconv.FormatInt(now.Add(18*day).Unix(), 10)+"\n" {
		t.Errorf("mark %q", b)
	}
}

// Both halves together stay under 5 MB.
func TestLogSizeIsFiveMegabytesForBoth(t *testing.T) {
	if 2*logLimit > 5<<20 {
		t.Errorf("two halves of %d are over 5 MB", logLimit)
	}
}
