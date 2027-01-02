//go:build panel && reverbox

package layout

import (
	"os"
	"path/filepath"
	"testing"
)

// An unnamed panel's name is what Home Assistant knows its actions by: one set up before this edition
// keeps it, and a new one keeps the edition's once it has an address.
func TestAPanelKeepsItsName(t *testing.T) {
	address := func(dir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "mac"), []byte("0200aabbccdd\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := t.TempDir()
	address(before)
	for range 2 {
		if got := panelName(before); got != "TECHO5 Panel" {
			t.Errorf("a panel set up before: %q", got)
		}
	}

	fresh := filepath.Join(t.TempDir(), "files")
	for range 2 {
		if got := panelName(fresh); got != "Reverbox Panel" {
			t.Errorf("a new panel: %q", got)
		}
		address(fresh)
	}
}
