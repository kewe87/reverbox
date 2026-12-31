//go:build !dot

package display

import (
	"os"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// The tests' own settings are Defaults, as of a device already set up with nothing chosen: without
// this the first read would take the machine for a new device, in the new device's skin.
func TestMain(m *testing.M) {
	config.Use(layout.StatePath)
	os.Exit(m.Run())
}
