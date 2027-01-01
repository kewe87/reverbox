//go:build reverbox && !dot && !spot

package display

// panelHomeSheet puts the settings sheet up, as a swipe from the top of the clock does.
func (d *Display) panelHomeSheet() { d.askFirst(func() { d.showSheet(true) }) }
