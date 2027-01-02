//go:build reverbox && panel

package brand

import "testing"

// On a panel the app is this product: its name and its versions.
func TestThePanelIsReverbox(t *testing.T) {
	for in, want := range map[string]string{
		"TECHO5 Panel":          "Reverbox Panel",
		"TECHO5 Panel (a tab)":  "Reverbox Panel (a tab)",
		"restart the TECHO5":    "restart the Reverbox",
		"the TECHO5 Cast app":   "the TECHO5 Cast app",
		"the TECHO5 Deck agent": "the TECHO5 Deck agent",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"v0.1.520900": "Reverbox 0.1.520900",
		"0.1.520900":  "Reverbox 0.1.520900",
		"v0.0.0-dev":  "v0.0.0-dev",
	} {
		if got := Version(in); got != want {
			t.Errorf("Version(%q) = %q, want %q", in, got, want)
		}
	}
}
