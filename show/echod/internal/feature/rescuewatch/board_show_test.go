//go:build linux && !dot && !spot && !panel

package rescuewatch

import (
	"os"
	"path/filepath"
	"testing"
)

// The switch is there only with both the script and a package, and the note that Wi-Fi has worked is written.
func TestShowHasAndSeen(t *testing.T) {
	dir := t.TempDir()
	wasScript, wasPackage, wasSeen := script, rescuePackage, seen
	t.Cleanup(func() { script, rescuePackage, seen = wasScript, wasPackage, wasSeen })
	script, rescuePackage = filepath.Join(dir, "rescue-now"), filepath.Join(dir, "manifest.json")
	seen = filepath.Join(dir, "misc", "echolocal", "rescue-wifi-seen")
	w := newWatcher()
	for _, p := range []string{script, rescuePackage} {
		if has() || len(w.Entities()) != 0 {
			t.Fatal("a way to a rescue system that is not there")
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if !has() || len(w.Entities()) != 1 {
		t.Fatal("no switch with script and package")
	}
	for range 2 {
		if err := beenOnline(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(seen); err != nil {
		t.Error(err)
	}
}
