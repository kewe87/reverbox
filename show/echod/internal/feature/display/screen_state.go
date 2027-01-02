//go:build !dot && !spot && !panel

package display

// Only a panel has an app that wants to know who has the screen (screen_state_panel.go).
func (d *Display) screenStateFrame() func() { return func() {} }

func (d *Display) screenStateScene(*scene) {}
