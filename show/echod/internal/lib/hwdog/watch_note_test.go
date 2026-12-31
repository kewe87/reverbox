package hwdog

import (
	"path/filepath"
	"testing"
	"time"
)

// The watch says what it is about to do before it does it, for the crash report.
func TestTheWatchSaysWhyBeforeItActs(t *testing.T) {
	run := t.TempDir()
	b := newBench(t, run, t.TempDir())
	b.w.note = func(what string) { b.did = append(b.did, "note: "+what) }
	b.pass(10 * time.Minute)
	b.daem = false
	b.pass(95 * time.Second)
	b.want(t, "note: no sign of life for 1m30s; restarting the daemon", "quit")

	if err := (Count{filepath.Join(run, "hang-restarts")}).Store(2); err != nil {
		t.Fatal(err)
	}
	b.did, b.daem, b.w.stage = nil, true, watching
	b.pass(time.Minute)
	b.daem = false
	b.pass(95 * time.Second)
	b.want(t, "note: restarting the daemon has not helped; restarting the device", "reboot")
}
