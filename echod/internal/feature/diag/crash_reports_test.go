package diag

import (
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/crashreport"
)

// The bundle names the crash reports and gives the start of the latest.
func TestTheBundleNamesTheCrashReports(t *testing.T) {
	dir := withCrashDir(t, nil)
	if got := crashReports(); got != "" {
		t.Errorf("no reports: %q", got)
	}
	s := &crashreport.Store{Dir: dir, Boot: "b", Now: time.Now, Synced: func() bool { return true },
		Uptime: func() time.Duration { return time.Second }}
	for _, part := range []string{"techo5", "addon-browser"} {
		if _, err := s.Add(crashreport.Incident{Part: part, Kind: crashreport.KindSignal,
			Reason: "signal: aborted", Stack: "the stack of " + part}); err != nil {
			t.Fatal(err)
		}
	}
	got := crashReports()
	for _, want := range []string{"-techo5: 1 times, signal: signal: aborted", "-addon-browser: 1 times",
		"--- the latest report ---", "the stack of addon-browser"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "the stack of techo5") {
		t.Errorf("more than the latest is quoted:\n%s", got)
	}
	if list := crashList(); list != "" {
		t.Errorf("the report folders are listed as kernel records:\n%s", list)
	}
}
