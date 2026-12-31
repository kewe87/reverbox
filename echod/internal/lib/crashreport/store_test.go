//go:build linux

package crashreport

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/redact"
)

func itoa(n int) string { return strconv.Itoa(n) }

// clocked is a store whose clock the test sets.
type clocked struct {
	*Store
	now    time.Time
	synced bool
	tick   time.Time
}

func newClocked(dir string) *clocked {
	c := &clocked{now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), synced: true, tick: time.Unix(1000, 0)}
	c.Store = testStore(dir, "boot-a")
	c.Now = func() time.Time { return c.now }
	c.Synced = func() bool { return c.synced }
	c.ticks = func() time.Time { return c.tick }
	return c
}

func (c *clocked) add(t *testing.T, where string) bool {
	t.Helper()
	isNew, err := c.Add(Incident{Part: "techo5", Kind: KindPanic, Reason: "panic: " + where, Where: where})
	if err != nil {
		t.Fatal(err)
	}
	return isNew
}

// A fault that repeats by the second is counted in memory, and put down with the next sweep.
func TestARepeatingCrashIsNotWrittenEveryTime(t *testing.T) {
	c := newClocked(t.TempDir())
	if !c.add(t, "a") {
		t.Fatal("no report for the first")
	}
	meta := filepath.Join(c.Dir, c.List()[0].Name, metaFile)
	before, _ := os.ReadFile(meta)
	for range 50 {
		c.tick = c.tick.Add(time.Second)
		if c.add(t, "a") {
			t.Fatal("a second report for the same crash")
		}
	}
	if after, _ := os.ReadFile(meta); string(after) != string(before) {
		t.Error("written within a minute of the last write")
	}
	c.Sweep()
	if list := c.List(); len(list) != 1 || list[0].Count != 51 {
		t.Fatalf("want one report counted 51 times, got %+v", list)
	}
	if n, _ := c.Recent(); n != 51 {
		t.Errorf("%d in the last week, want 51", n)
	}
}

func TestNoMoreThanTwentyReports(t *testing.T) {
	c := newClocked(t.TempDir())
	for i := range 30 {
		c.add(t, "place "+string(rune('A'+i)))
	}
	list := c.List()
	if len(list) != MaxReports {
		t.Fatalf("%d reports, want %d", len(list), MaxReports)
	}
	if list[0].Reason != "panic: place "+string(rune('A'+29)) || list[19].Reason != "panic: place "+string(rune('A'+10)) {
		t.Errorf("the oldest did not go: %s .. %s", list[0].Reason, list[19].Reason)
	}
}

func TestNoMoreThanFiveMegabytes(t *testing.T) {
	c := newClocked(t.TempDir())
	for i := range 10 {
		c.add(t, "place "+string(rune('A'+i)))
	}
	for _, r := range c.List() {
		record(t, filepath.Join(c.Dir, r.Name), "more", strings.Repeat("x", 1<<20))
	}
	c.Sweep()
	var total int64
	list := c.List()
	for _, r := range list {
		total += size(filepath.Join(c.Dir, r.Name))
	}
	if total > MaxBytes || len(list) != 4 || list[0].Reason != "panic: place J" {
		t.Errorf("%d reports of %d bytes, the latest %q", len(list), total, list[0].Reason)
	}
}

func TestGoneAfterSevenDays(t *testing.T) {
	c := newClocked(t.TempDir())
	c.add(t, "a")
	c.now = c.now.Add(6 * 24 * time.Hour)
	c.add(t, "b")
	c.Sweep()
	if len(c.List()) != 2 {
		t.Fatal("gone within the week")
	}
	c.now = c.now.Add(25 * time.Hour)
	c.Sweep()
	list := c.List()
	if len(list) != 1 || list[0].Reason != "panic: b" {
		t.Fatalf("want only the one from a day ago, got %+v", list)
	}
	c.now = c.now.Add(8 * 24 * time.Hour)
	c.Sweep()
	if len(c.List()) != 0 {
		t.Error("still there after eight days")
	}
}

// Before the clock is set nothing is deleted for its age, whatever the clock reads; once it is, a
// report gets its true date.
func TestAWrongClockDeletesNothing(t *testing.T) {
	c := newClocked(t.TempDir())
	c.add(t, "before") // with a good clock
	up := 30 * time.Second
	c.Uptime = func() time.Duration { return up }
	c.synced, c.now = false, time.Date(2069, 1, 1, 0, 0, 0, 0, time.UTC)
	c.add(t, "after")
	c.Sweep()
	list := c.List()
	if len(list) != 2 {
		t.Fatalf("a wrong clock deleted: %+v", list)
	}
	if !strings.HasPrefix(list[0].Name, undated) {
		t.Errorf("named by a clock that is not set: %s", list[0].Name)
	}
	if n, _ := c.Recent(); n != 2 {
		t.Errorf("%d in the last week", n)
	}
	// The clock is set ten minutes later.
	up += 10 * time.Minute
	c.synced, c.now = true, time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)
	c.Sweep()
	list = c.List()
	want := c.now.Add(-10 * time.Minute)
	if len(list) != 2 || list[0].Times[0].T != want.Unix() {
		t.Fatalf("not dated to %v: %+v", want, list)
	}
	if list[0].Name != want.Local().Format("20060102-150405")+"-techo5" {
		t.Errorf("name %q", list[0].Name)
	}
}

func TestSecretsAreRemoved(t *testing.T) {
	c := newClocked(t.TempDir())
	red := redact.New()
	red.Known("wifi", "Hausnetz-42")
	red.Known("device", "Kitchen Show")
	c.Scrubber = func() func(string) string { return func(s string) string { return Scrub(red, s) } }
	secrets := []string{
		"abcdef123456789", "eyJhbGciOiJIUzI1NiJ9.eyJpc3MiOiIxIn0.c2lnbmF0dXJl", "Hausnetz-42",
		"G090LF1180450ABC", "OtherNet", "turn on the bedroom light", "the lights are on", "Kitchen Show",
		"hunter2hunter2", "Zm9vYmFyYmF6",
	}
	_, err := c.Add(Incident{Part: "techo5", Kind: KindPanic, Where: "x",
		Reason: "panic: request failed access_token=abcdef123456789",
		Stack:  "Authorization: Bearer Zm9vYmFyYmF6\nhttp://admin:hunter2hunter2@cam.local/x",
		Log: []string{
			"I [ 1.00] wifi: joined ssid=OtherNet", "I [ 2.00] wifi: joined Hausnetz-42 as Kitchen Show",
			`I [ 3.00] heard slot=1 text="turn on the bedroom light"`, `I [ 4.00] reply said="the lights are on"`,
			"W [ 5.00] got eyJhbGciOiJIUzI1NiJ9.eyJpc3MiOiIxIn0.c2lnbmF0dXJl",
		},
		Kernel: "[ 1.0] serial G090LF1180450ABC"})
	if err != nil {
		t.Fatal(err)
	}
	r := c.List()[0]
	all := Text(c.Dir, r.Name) + r.Reason
	for _, s := range secrets {
		if strings.Contains(all, s) {
			t.Errorf("%q is in the report:\n%s", s, all)
		}
	}
	if !strings.Contains(all, "wifi: joined") || !strings.Contains(all, "heard slot=1") {
		t.Errorf("the lines themselves are gone:\n%s", all)
	}
}

// What is set aside for a later report is cleaned as well.
func TestSecretsAreNotSetAside(t *testing.T) {
	dir := t.TempDir()
	if err := addPending(dir, []Incident{{Reason: "password=hunter2hunter2",
		Log: []string{`heard text="turn on the light"`}, Stack: "token=abcdef123456", Kernel: "G090LF1180450ABC"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, pendingDir, pending(dir)[0]))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"hunter2", "turn on", "abcdef123456", "G090LF"} {
		if strings.Contains(string(b), s) {
			t.Errorf("%q is set aside: %s", s, b)
		}
	}
}

// A write that fails leaves no half report, says so and keeps the evidence for later.
func TestAFailedWriteBlocksNothing(t *testing.T) {
	// In a process of its own: the limit would fail the test runner's own files too.
	const limited = "CRASHREPORT_TEST_LIMITED"
	if os.Getenv(limited) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAFailedWriteBlocksNothing$", "-test.v")
		cmd.Env = append(os.Environ(), limited+"=1")
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("%v:\n%s", err, out)
		}
		return
	}
	// A file size limit of a few bytes fails a write partway, as a full disk does.
	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	dir := t.TempDir()
	if err := addPending(filepath.Join(dir, "crash"), []Incident{{Part: "techo5", Kind: KindPanic, Reason: "p",
		Stack: strings.Repeat("s", 4096)}}); err != nil {
		t.Fatal(err)
	}
	c := newClocked(dir)
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	limit := func(n uint64) {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: old.Max}); err != nil {
			t.Fatal(err)
		}
	}
	limit(64)
	n := c.Collect()
	_, err := c.Add(Incident{Part: "techo5", Kind: KindPanic, Reason: "q"})
	tr, f := Begin(testEnv(dir, "boot-a"))
	tr.Stop(nil)
	limit(old.Cur)
	if f != nil {
		f.Close()
	}

	if n != 0 || err == nil {
		t.Errorf("collected %d, err %v; want nothing and an error", n, err)
	}
	if entries, _ := os.ReadDir(c.Dir); len(c.List()) != 0 {
		t.Errorf("a half report is left: %v", entries)
	} else {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), newPrefix) {
				t.Errorf("left behind: %s", e.Name())
			}
		}
	}
	if c.Collect() != 1 || len(c.List()) != 1 {
		t.Error("the evidence did not wait for a write that works")
	}
}

// A folder that cannot be made at all stops nothing either.
func TestNoFolderNoReport(t *testing.T) {
	dir := t.TempDir()
	record(t, dir, "crash", "a file where the folder should be")
	tr, f := Begin(testEnv(dir, "boot-a"))
	if f != nil {
		t.Error("a crash file in a folder that is not one")
	}
	tr.Stop(nil)
	s := testStore(dir, "boot-a")
	s.Collect()
	if _, err := s.Add(Incident{Part: "x", Kind: KindExit, Reason: "r"}); err == nil {
		t.Error("no error")
	}
	s.Sweep()
}

// A daemon that keeps dying before it can make reports does not pile up evidence.
func TestPendingEvidenceIsBounded(t *testing.T) {
	dir := t.TempDir()
	for range 12 {
		daemon(t, dir, "panic", nil, 0)
	}
	_, f := Begin(testEnv(dir, "boot-a"))
	f.Close()
	if n := len(pending(filepath.Join(dir, "crash"))); n != maxPending {
		t.Errorf("%d starts' evidence waiting, want %d", n, maxPending)
	}
}

// An add-on's program, the Browser's among them, that dies.
func TestAddonCrash(t *testing.T) {
	cmd := exec.Command("sh", "-c", "kill -SEGV $$")
	err := cmd.Run()
	if err == nil {
		t.Fatal("the program did not die")
	}
	c := newClocked(t.TempDir())
	log := []string{"[techo5] started 0.2.0 as user 30001", "WPEWebProcess: loading page"}
	if _, err := c.Add(AddonExit("browser", "0.2.0", err.Error(), cmd.Process.Pid, log, "")); err != nil {
		t.Fatal(err)
	}
	r := c.List()[0]
	if r.Part != "addon-browser" || r.Kind != KindSignal || !strings.HasSuffix(r.Name, "-addon-browser") {
		t.Errorf("%+v", r)
	}
	if text := Text(c.Dir, r.Name); !strings.Contains(text, "segmentation fault") || !strings.Contains(text, "WPEWebProcess") {
		t.Errorf("report:\n%s", text)
	}

	// One written in Go says where; an earlier run's panic in the same log is not this exit's.
	gone := []string{"panic: old one", "[techo5] started 1 as user 30001", "panic: boom", "", "goroutine 1 [running]:",
		"main.work(0x1)", "\t/src/main.go:7 +0x1c"}
	in := AddonExit("jarvis", "1", "exit status 2", 9, gone, "")
	if in.Kind != KindPanic || in.Where != "main.work main.go:7" || !strings.HasPrefix(in.Stack, "panic: boom") {
		t.Errorf("%+v", in)
	}
	in = AddonExit("jarvis", "1", "signal: killed", 9, log, "Out of memory: Killed process 9 (browser)")
	if in.Kind != KindOOM {
		t.Errorf("kind %q", in.Kind)
	}
	if in = AddonExit("jarvis", "1", "signal: killed", 8, log, "Killed process 9 (browser)"); in.Kind != KindSignal {
		t.Errorf("another program's kill: kind %q", in.Kind)
	}
}
