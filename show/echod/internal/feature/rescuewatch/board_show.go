//go:build linux && !dot && !spot && !panel

package rescuewatch

import (
	"os"
	"path/filepath"
)

// An Echo Show's rescue system is a package in the slot store, so it may be there or not whatever the image
// says. seen is the note that Wi-Fi has worked here once: before that nothing is gone to for want of it
// (techo5-rescue-now reads it). Variables for the tests.
var (
	rescuePackage = "/store/techo5-rescue/manifest.json"
	seen          = "/data/misc/echolocal/rescue-wifi-seen"
)

// has is whether there is a way into a rescue system: the script in the image and the package in the store.
func has() bool {
	for _, p := range []string{script, rescuePackage} {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

// beenOnline is told that the device has been on a network for a while.
func beenOnline() error {
	if _, err := os.Stat(seen); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(seen), 0o700); err != nil {
		return err
	}
	return os.WriteFile(seen, []byte("yes\n"), 0o600)
}
