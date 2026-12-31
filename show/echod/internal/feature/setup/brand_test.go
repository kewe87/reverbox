//go:build !reverbox

package setup

import (
	"strings"
	"testing"
)

// Without the reverbox tag the setup page is TECHO5's: its title, no mark and no line of another name.
func TestTecho5SetupPages(t *testing.T) {
	for name, page := range allPages(t) {
		if !strings.Contains(page, "<title>TECHO5 setup</title>") {
			t.Errorf("%s: not the title", name)
		}
		for _, never := range []string{`rel="icon"`, "Reverbox", "h1::before"} {
			if strings.Contains(page, never) {
				t.Errorf("%s: carries %q", name, never)
			}
		}
	}
}
