//go:build panel

package display

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelscreen"
)

// portraitDisplay is a display on dev as Start leaves it: the renderer made for the device's canvas.
// What the portrait code keeps for the process is put back when the test ends.
func portraitDisplay(t *testing.T, dev *screen.Device) *Display {
	t.Helper()
	d := &Display{dev: dev, r: newRenderer(dev.Canvas()), poke: make(chan struct{}, 1), on: true}
	wide, pw := glowWide.Load(), panelWide.Load()
	told := tellScreenSize
	tellScreenSize = func(int, int, int, int, int, int) {}
	t.Cleanup(func() {
		port.mu.Lock()
		port.dev, port.band, port.tall = nil, nil, nil
		port.mu.Unlock()
		port.dropped.Store(false)
		portLook.Store(nil)
		panelscreen.OnDrop(nil)
		touch.SetFrame(0, 0)
		glowWide.Store(wide)
		panelWide.Store(pw)
		tellScreenSize = told
	})
	d.portraitBegin()
	return d
}
