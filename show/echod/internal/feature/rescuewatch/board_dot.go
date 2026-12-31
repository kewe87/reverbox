//go:build dot && linux && !panel

package rescuewatch

import "os"

// has is whether this image has a rescue system to speak of.
func has() bool {
	_, err := os.Stat(script)
	return err == nil
}

// beenOnline is told that the device has been on a network for a while. A Dot's rescue system notes that for
// itself when it is installed.
func beenOnline() error { return nil }
