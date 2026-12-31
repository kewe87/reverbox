//go:build linux

package crashreport

// Each way a run can end, with a real process that ends that way: the test binary runs itself as the
// daemon, and this process is then the start after it.

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"
)

const asDaemon = "CRASHREPORT_TEST_DAEMON"

// TestMain runs the test binary as a daemon where asked: it marks itself, says so and waits to be
// ended, or panics.
func TestMain(m *testing.M) {
	dir := os.Getenv(asDaemon)
	if dir == "" {
		os.Exit(m.Run())
	}
	log, err := os.OpenFile(filepath.Join(dir, "techo5.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(3)
	}
	_, _ = log.WriteString(startMark + " v9 at now\nI [  1.00] the last thing before it ended\n")
	t, f := Begin(testEnv(dir, "boot-a"))
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	switch os.Getenv("CRASHREPORT_TEST_END") {
	case "panic":
		blowUp()
	case "clean":
		t.Stop(nil)
		os.Exit(0)
	case "error":
		t.Stop(errors.New("the capture could not be started"))
		os.Exit(1)
	}
	os.Stdout.WriteString("up\n")
	time.Sleep(time.Minute)
	os.Exit(4)
}

//go:noinline
func blowUp() { panic("the test's panic") }

// testEnv is a start on a device with its files in dir.
func testEnv(dir, boot string) Env {
	return Env{Dir: filepath.Join(dir, "crash"), LogPath: filepath.Join(dir, "techo5.log"),
		BootLog: filepath.Join(dir, "boot.log"), Version: "v9", PID: os.Getpid(), BootID: boot,
		BootReason: "unknown", Uptime: 100 * time.Second}
}

func testStore(dir, boot string) *Store {
	return &Store{Dir: filepath.Join(dir, "crash"), Boot: boot, Now: time.Now,
		Synced: func() bool { return true }, Uptime: func() time.Duration { return 200 * time.Second },
		Scrubber: func() func(string) string { return func(s string) string { return Scrub(nil, s) } }}
}

// daemon runs the daemon to the end end names; signal ends one that waits, and before, where set, is
// done while it is up. It returns its pid.
func daemon(t *testing.T, dir, end string, before func(), signal syscall.Signal) int {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), asDaemon+"="+dir, "CRASHREPORT_TEST_END="+end)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if signal != 0 {
		if line, _ := bufio.NewReader(out).ReadString('\n'); line != "up\n" {
			t.Fatalf("the daemon did not come up: %q", line)
		}
		if before != nil {
			before()
		}
		if err := cmd.Process.Signal(signal); err != nil {
			t.Fatal(err)
		}
	}
	_ = cmd.Wait()
	return cmd.Process.Pid
}

// next is the start after: it looks at what was left and makes the reports.
func next(t *testing.T, dir string, change func(*Env)) []Report {
	t.Helper()
	env := testEnv(dir, "boot-a")
	if change != nil {
		change(&env)
	}
	// The start script's line for this run, and the run itself ending cleanly afterwards, so that the
	// next one in a test finds nothing of it.
	logLine(t, env.LogPath, startMark+" v9 at later\n")
	tr, f := Begin(env)
	if f != nil {
		f.Close()
	}
	defer tr.Stop(nil)
	s := testStore(dir, env.BootID)
	s.Collect()
	return s.List()
}

func logLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
}

func one(t *testing.T, dir string, list []Report, kind string, has ...string) string {
	t.Helper()
	if len(list) != 1 {
		t.Fatalf("%d reports, want 1: %+v", len(list), list)
	}
	if list[0].Kind != kind {
		t.Errorf("kind %q, want %q (%s)", list[0].Kind, kind, list[0].Reason)
	}
	text := Text(filepath.Join(dir, "crash"), list[0].Name)
	for _, want := range has {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	return text
}

func TestPanicInTheDaemon(t *testing.T) {
	dir := t.TempDir()
	daemon(t, dir, "panic", nil, 0)
	list := next(t, dir, nil)
	one(t, dir, list, KindPanic, "panic: the test's panic", "crashreport.blowUp", "the last thing before it ended",
		"version: v9", "part: techo5", "MemTotal:")
	if !strings.Contains(list[0].Reason, "the test's panic") || !strings.HasSuffix(list[0].Name, "-techo5") {
		t.Errorf("name %q, reason %q", list[0].Name, list[0].Reason)
	}
}

// The same panic again is counted, not written again.
func TestTheSameCrashIsCounted(t *testing.T) {
	dir := t.TempDir()
	for range 3 {
		daemon(t, dir, "panic", nil, 0)
		next(t, dir, nil)
	}
	list := testStore(dir, "boot-a").List()
	if len(list) != 1 || list[0].Count != 3 {
		t.Fatalf("want one report counted 3 times, got %+v", list)
	}
}

func TestEndedBySignal(t *testing.T) {
	for name, c := range map[string]struct {
		signal syscall.Signal
		kind   string
		has    string
	}{
		"abort": {syscall.SIGABRT, KindSignal, "signal SIGABRT"},
		"kill":  {syscall.SIGKILL, KindKilled, "ended without a trace"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			daemon(t, dir, "", nil, c.signal)
			one(t, dir, next(t, dir, nil), c.kind, c.has, "the last thing before it ended")
		})
	}
}

func TestOutOfMemory(t *testing.T) {
	dir := t.TempDir()
	pid := daemon(t, dir, "", nil, syscall.SIGKILL)
	list := next(t, dir, func(e *Env) {
		e.Dmesg = func() string {
			return "[  9.0] Out of memory: Killed process " + itoa(pid) + " (techo5) total-vm:1kB\n"
		}
	})
	one(t, dir, list, KindOOM, "out of memory", "Killed process")
}

// The hang watch writes its note and asks the daemon to quit, which has the runtime write every stack.
func TestEndedByTheHangWatch(t *testing.T) {
	dir := t.TempDir()
	crash := filepath.Join(dir, "crash")
	daemon(t, dir, "", func() { HangNote(crash, "no sign of life for 1m30s") }, syscall.SIGQUIT)
	one(t, dir, next(t, dir, nil), KindWatchdog, "no sign of life for 1m30s", "goroutine ")
	if _, err := os.Stat(filepath.Join(crash, hangFile)); err == nil {
		t.Error("the hang note is still there for the next start")
	}
}

func TestStoppedWithAnError(t *testing.T) {
	dir := t.TempDir()
	daemon(t, dir, "error", nil, 0)
	one(t, dir, next(t, dir, nil), KindError, "the capture could not be started")
}

// A clean stop, a restart that was asked for and a power cut are not crashes.
func TestNoReportWithoutACrash(t *testing.T) {
	t.Run("clean stop", func(t *testing.T) {
		dir := t.TempDir()
		daemon(t, dir, "clean", nil, 0)
		if list := next(t, dir, nil); len(list) != 0 {
			t.Errorf("a clean stop made %+v", list)
		}
		// Nor is one after a reboot, whatever the board calls it.
		daemon(t, dir, "clean", nil, 0)
		if list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "watchdog" }); len(list) != 0 {
			t.Errorf("a clean reboot made %+v", list)
		}
	})
	t.Run("power cut", func(t *testing.T) {
		dir := t.TempDir()
		daemon(t, dir, "", nil, syscall.SIGKILL)
		if list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "power" }); len(list) != 0 {
			t.Errorf("a power cut made %+v", list)
		}
	})
	t.Run("the daemon restarting the device", func(t *testing.T) {
		dir := t.TempDir()
		tr, f := Begin(testEnv(dir, "boot-a"))
		f.Close()
		tr.Expected()
		if list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "watchdog" }); len(list) != 0 {
			t.Errorf("made %+v", list)
		}
	})
}

func TestRestartedByTheHardwareWatchdog(t *testing.T) {
	dir := t.TempDir()
	daemon(t, dir, "", nil, syscall.SIGKILL)
	crash := filepath.Join(dir, "crash")
	record(t, crash, "00001-bbbbbbbb-console-ramoops", "[ 50.0] mmc0: timeout\n[ 51.0] the last line before the reset\n")
	list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "bbbbbbbb-2", "watchdog" })
	one(t, dir, list, KindWatchdog, "restarted by its watchdog", "the last line before the reset")
}

func record(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const panicRecord = `[ 7000.0] spi: a line before
[ 7080.100] Unable to handle kernel NULL pointer dereference at virtual address 0000000000000010
[ 7080.101] pc : mtk_spi_interrupt+0x5c/0x218
[ 7080.120] Kernel panic - not syncing: Fatal exception in interrupt
`

const cleanRecord = `[ 1.0] ramoops: attached 0x10000@0x4f000000
[ 2.0] DEBUG: verbose
[ 3.0] mtk-wdt: Watchdog enabled (timeout=31 sec, nowayout=0)
[ 90.0] reboot: Restarting system
`

func TestKernelCrashFromPstore(t *testing.T) {
	dir := t.TempDir()
	crash := filepath.Join(dir, "crash")
	record(t, crash, ".count", "3\n")
	record(t, crash, "00003-bbbbbbbb-dmesg-ramoops-0", panicRecord)
	record(t, crash, "00003-bbbbbbbb-console-ramoops", "[ 1.0] the console of the same boot\n")
	list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "bbbbbbbb-2", "panic" })
	one(t, dir, list, KindKernel, "Kernel panic - not syncing", "where: mtk_spi_interrupt", "the console of the same boot",
		"part: kernel")
	left, _ := filepath.Glob(filepath.Join(crash, "00003-*"))
	if len(left) != 0 {
		t.Errorf("the records are still there: %v", left)
	}
}

// An oops the kernel carried on from, then an ordinary restart, is a kernel crash all the same.
func TestKernelOopsInAConsoleRecord(t *testing.T) {
	dir := t.TempDir()
	record(t, filepath.Join(dir, "crash"), "00004-cccccccc-console-ramoops",
		"[ 5.0] Internal error: Oops: 17 [#1] SMP\n[ 5.1] PC is at foo_probe+0x10/0x20\n[ 9.0] reboot: Restarting system\n")
	one(t, dir, next(t, dir, nil), KindKernel, "Internal error", "where: foo_probe")
}

func TestCleanRestartRecordsAreDropped(t *testing.T) {
	dir := t.TempDir()
	crash := filepath.Join(dir, "crash")
	for _, name := range []string{"00001-aaaaaaaa-console-ramoops", "00002-bbbbbbbb-console-ramoops", "20261020-120828-console-ramoops"} {
		record(t, crash, name, cleanRecord)
	}
	if list := next(t, dir, func(e *Env) { e.BootID = "bbbbbbbb-2" }); len(list) != 0 {
		t.Errorf("clean restarts made %+v", list)
	}
	left, _ := filepath.Glob(filepath.Join(crash, "*console*"))
	if len(left) != 0 {
		t.Errorf("clean records are kept: %v", left)
	}
}

func TestFallbackToTheOtherSlot(t *testing.T) {
	for reason, want := range map[string]int{"recovery": 1, "watchdog": 1, "update": 0, "restart": 0} {
		t.Run(reason, func(t *testing.T) {
			dir := t.TempDir()
			record(t, dir, "boot.log", "12.0 slot b: daemon did not settle\n")
			slot := SlotState{Booted: "a", Other: "b", State: "trial 3", Release: "v2"}
			env := testEnv(dir, "boot-a")
			env.Slot = func() (SlotState, bool) { return slot, true }
			tr, f := Begin(env)
			f.Close()
			tr.Stop(nil)
			slot.State = "bad"
			list := next(t, dir, func(e *Env) {
				e.BootID, e.BootReason = "boot-b", reason
				e.Slot = env.Slot
			})
			if len(list) != want {
				t.Fatalf("%d reports, want %d: %+v", len(list), want, list)
			}
			if want == 0 {
				return
			}
			one(t, dir, list, KindFallback, "slot b (v2) is bad", "did not settle")
			// Told once: the slot stays bad.
			if again := next(t, dir, func(e *Env) { e.BootID, e.BootReason, e.Slot = "boot-c", reason, env.Slot }); again[0].Count != 1 {
				t.Errorf("counted %d times", again[0].Count)
			}
		})
	}
}

// boot.sh keeps what echod would make a report of and drops what echod would drop.
func TestBootScriptHasTheSameRuleForACleanRestart(t *testing.T) {
	b, err := os.ReadFile("../../../../tools/linux/rootfs/etc/techo5/boot.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(string(b), "\r\n", "\n")
	from := strings.Index(script, "t5_clean_restart() {")
	// The function ends at the brace as far in as its first line: the Echo 2nd gen's boot.sh defines it
	// inside another block.
	indent := script[strings.LastIndex(script[:max(from, 0)], "\n")+1 : max(from, 0)]
	end := "\n" + indent + "}\n"
	to := strings.Index(script[max(from, 0):], end)
	if from < 0 || to < 0 {
		t.Fatal("boot.sh has no t5_clean_restart")
	}
	fn := script[from : from+to+len(end)]
	if !strings.Contains(script, `if t5_clean_restart "$f"; then`) {
		t.Fatal("boot.sh does not ask it before keeping a record")
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"clean":               cleanRecord,
		"no restart line":     "[ 1.0] an ordinary line\n",
		"oops":                "[ 5.0] Internal error: Oops: 17\n" + cleanRecord,
		"bug":                 "[ 5.0] BUG: scheduling while atomic\n" + cleanRecord,
		"kernel bug":          "[ 5.0] kernel BUG at mm/slub.c:3!\n" + cleanRecord,
		"lockup":              "[ 5.0] watchdog: BUG: soft lockup - CPU#1 stuck\n" + cleanRecord,
		"stall":               "[ 5.0] rcu: INFO: rcu_preempt self-detected stall on CPU\n" + cleanRecord,
		"panic":               panicRecord + cleanRecord,
		"restart long before": "[ 1.0] reboot: Restarting system\n" + strings.Repeat("[ 2.0] more\n", 30),
		"echo 2":              echo2Clean,
	} {
		path := filepath.Join(dir, "console-ramoops")
		record(t, dir, "console-ramoops", body)
		err := exec.Command("sh", "-c", fn+`t5_clean_restart "$0"`, path).Run()
		if shell, mine := err == nil, cleanRestart(body); shell != mine || mine != (name == "clean" || name == "echo 2") {
			t.Errorf("%s: boot.sh says clean=%v, echod %v", name, shell, mine)
		}
	}
	record(t, dir, "dmesg-ramoops-0", cleanRecord)
	if exec.Command("sh", "-c", fn+`t5_clean_restart "$0"`, filepath.Join(dir, "dmesg-ramoops-0")).Run() == nil {
		t.Error("a dmesg record counts as a clean restart")
	}
}
