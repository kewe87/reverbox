//go:build reverbox && spot

package display

// panelHomeSheet puts the settings screen up.
func (d *Display) panelHomeSheet() {
	d.askFirst(func() { d.locked(d.openSettings) })
	d.wake()
}
