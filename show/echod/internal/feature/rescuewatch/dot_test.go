//go:build dot && linux && !panel

package rescuewatch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The switch is there only on a device with a rescue system, is on until somebody turns it off, and what was
// chosen is what the watching goes by.
func TestSwitch(t *testing.T) {
	was := script
	t.Cleanup(func() {
		script = was
		_ = config.Set().Rescue().Stays(false)
	})
	w := newWatcher()
	script = filepath.Join(t.TempDir(), "rescue-now")
	if len(w.Entities()) != 0 {
		t.Error("a switch with nowhere to go")
	}
	if err := os.WriteFile(script, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if len(w.Entities()) != 1 {
		t.Fatal("no switch")
	}
	if !wanted() {
		t.Error("off before anybody chose")
	}
	w.auto.OnCommand(false)
	if wanted() {
		t.Error("still wanted after it was switched off")
	}
	w.auto.OnCommand(true)
	if !wanted() {
		t.Error("not wanted after it was switched on")
	}
}
