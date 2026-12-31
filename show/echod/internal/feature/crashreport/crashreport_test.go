//go:build linux

package crashreport

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/crashreport"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

const asDaemon = "CRASHREPORT_TEST_DAEMON"

// Start has the runtime write a panic where the next start finds it, and Stop with an error marks the
// run as ended by it. The test binary runs itself as the daemon.
func TestStartCatchesAPanic(t *testing.T) {
	if dir := os.Getenv(asDaemon); dir != "" {
		crashDir, enabled = filepath.Join(dir, "crash"), func() bool { return true }
		logPath, bootLog = filepath.Join(dir, "techo5.log"), ""
		procSys = filepath.Join(dir, "sys")
		Start()
		panic("the daemon's own")
	}
	dir := t.TempDir()
	kernelSettings(t, filepath.Join(dir, "sys"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestStartCatchesAPanic$")
	cmd.Env = append(os.Environ(), asDaemon+"="+dir)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("the daemon did not panic: %s", out)
	}
	wantSettings(t, filepath.Join(dir, "sys"))
	crash := filepath.Join(dir, "crash")
	tr, f := crashreport.Begin(crashreport.Env{Dir: crash, BootID: bootID()})
	f.Close()
	tr.Stop(nil)
	s := &crashreport.Store{Dir: crash, Now: time.Now, Synced: func() bool { return true }, Uptime: uptime}
	s.Collect()
	list := s.List()
	if len(list) != 1 || list[0].Kind != crashreport.KindPanic || !strings.Contains(list[0].Reason, "the daemon's own") {
		t.Fatalf("%+v", list)
	}
}

// The component makes reports of what it is told, and says in Home Assistant how many there were in the
// week and what the latest was, in English or German.
func TestTheSensors(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	dir := t.TempDir()
	oldDir, oldNTP, oldEnabled := crashDir, ntpSet, enabled
	t.Cleanup(func() { crashDir, ntpSet, enabled = oldDir, oldNTP, oldEnabled })
	crashDir, ntpSet = filepath.Join(dir, "crash"), filepath.Join(dir, "ntp-set")
	enabled = func() bool { return true }
	if err := os.WriteFile(ntpSet, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	r := newReports()
	r.Restore(config.Config{})
	if r.count.Name != "Crashes in the last 7 days" || r.last.Name != "Last crash" {
		t.Errorf("names %q, %q", r.count.Name, r.last.Name)
	}
	defer safe.Recovered.Listen(r.recovered)()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = r.Run(ctx); close(done) }()
	for range 2 {
		safe.Go("a test", func() { panic("boom") })
	}
	deadline := time.Now().Add(20 * time.Second)
	for r.count.Get() != 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	if r.count.Get() != 2 {
		t.Fatalf("count %v, want 2", r.count.Get())
	}
	if got := r.last.Get(); !strings.HasPrefix(got, "techo5: program error (panic in a test (recovered): boom)") {
		t.Errorf("last crash %q", got)
	}

	var de config.Config
	de.Screen.Language = "de"
	r.Restore(de)
	r.publish()
	if r.count.Name != "Abstürze der letzten 7 Tage" || r.last.Name != "Letzter Absturz" {
		t.Errorf("names %q, %q", r.count.Name, r.last.Name)
	}
	if got := r.last.Get(); !strings.HasPrefix(got, "techo5: Programmfehler (") {
		t.Errorf("last crash %q", got)
	}
	if describe("de", nil) != "Keiner" || describe("en", nil) != "None" {
		t.Error("no crash is not said")
	}
}
