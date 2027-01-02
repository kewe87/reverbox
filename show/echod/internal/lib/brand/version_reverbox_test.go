//go:build reverbox && !panel

package brand

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// What a person reads for a version: never the interim 999 nor a build's tail.
func TestVersionAsRead(t *testing.T) {
	for v, want := range map[string]string{
		"v2026.12.5-test1":            "Reverbox 2026.12.5 (Test 1)",
		"2026.12.5":                   "Reverbox 2026.12.5",
		"v999.0.0_panelowner5-1.6.91": "Reverbox (TECHO5 1.6.91)",
		"v999.0.0_reverbox1-1.6.91":   "Reverbox (TECHO5 1.6.91)",
		"v1.6.91":                     "TECHO5 1.6.91",
		"v0.0.0-dev":                  "v0.0.0-dev",
		"":                            "",
	} {
		if got := Version(v); got != want {
			t.Errorf("Version(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestBasedOn(t *testing.T) {
	was := layout.TECHO5Base
	t.Cleanup(func() { layout.TECHO5Base = was })
	layout.TECHO5Base = ""
	if got := BasedOn("Based on %s"); got != "" {
		t.Errorf("with no base told: %q", got)
	}
	layout.TECHO5Base = "v1.6.91"
	if got := BasedOn("Based on %s"); got != "Based on TECHO5 1.6.91" {
		t.Errorf("BasedOn = %q", got)
	}
	want := `Reverbox baut auf <a href="https://github.com/HuskerMinion/techo5">TECHO5</a> 1.6.91 auf.`
	if got := Notice("de"); got != want {
		t.Errorf("Notice = %q", got)
	}
}
