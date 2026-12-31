//go:build linux

package crashreport

// The records as the Echo 2nd gen's boot.sh copies them: named by the time, with no count and no boot id.

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// echo2Clean is the console of an ordinary restart there: the kernel says at its start that ramoops
// found a bad header, and the record ends in the line of its error correction.
const echo2Clean = `[    0.000000] ramoops: error in header
[    0.000000] console [ramoops-1] enabled
[    0.421000] pstore: Registered ramoops as persistent store backend
[    1.902000] mtk-wdt 10007000.watchdog: Watchdog enabled (timeout=31 sec, nowayout=0)
[ 3601.120000] reboot: Restarting system

ECC: No errors detected
`

func TestEcho2OldCleanRecordsGo(t *testing.T) {
	if !cleanRestart(echo2Clean) {
		t.Fatal("an ordinary restart of an Echo 2nd gen does not count as clean")
	}
	dir := t.TempDir()
	crash := filepath.Join(dir, "crash")
	for _, name := range []string{"20100101-000012-console-ramoops-0", "20261010-101010-console-ramoops-0",
		"20261011-101010-console-ramoops-0", "20261012-101010-412-last_kmsg", "00007-aaaaaaaa-console-ramoops"} {
		record(t, crash, name, echo2Clean)
	}
	daemon(t, dir, "clean", nil, 0)
	if list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "restart" }); len(list) != 0 {
		t.Errorf("clean restarts made %+v", list)
	}
	left, _ := filepath.Glob(filepath.Join(crash, "*-*"))
	if len(left) != 0 {
		t.Errorf("old records are kept: %v", left)
	}
}

// A panic leaves dmesg and console under one time: one report, counted once.
func TestEcho2KernelPanic(t *testing.T) {
	dir := t.TempDir()
	crash := filepath.Join(dir, "crash")
	daemon(t, dir, "", nil, syscall.SIGKILL)
	record(t, crash, "20100101-000012-dmesg-ramoops-0", "Panic#1 Part1\n"+panicRecord)
	record(t, crash, "20100101-000012-console-ramoops-0", echo2Clean[:40]+panicRecord+"\nECC: No errors detected\n")
	list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "panic" })
	one(t, dir, list, KindKernel, "Kernel panic - not syncing", "where: mtk_spi_interrupt", "ECC: No errors")
	if list[0].Count != 1 || list[0].Times[0].Boot != "boot-b" {
		t.Errorf("counted %d times, of boot %q", list[0].Count, list[0].Times[0].Boot)
	}
}

// What the kernel said before a watchdog restart goes with the report, from pstore or from last_kmsg.
func TestEcho2WatchdogKeepsTheConsole(t *testing.T) {
	for _, name := range []string{"20100101-000012-console-ramoops-0", "20100101-000012-412-last_kmsg"} {
		dir := t.TempDir()
		crash := filepath.Join(dir, "crash")
		daemon(t, dir, "", nil, syscall.SIGKILL)
		record(t, crash, name, "[ 50.0] the last line before the reset\n\nECC: No errors detected\n")
		list := next(t, dir, func(e *Env) { e.BootID, e.BootReason = "boot-b", "watchdog" })
		one(t, dir, list, KindWatchdog, "the last line before the reset")
		if _, err := os.Stat(filepath.Join(crash, name)); err == nil {
			t.Errorf("%s is kept", name)
		}
	}
}
