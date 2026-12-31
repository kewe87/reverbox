//go:build reverbox && !dot && !spot && !panel

package update

import (
	"errors"
	"fmt"
	"strings"
)

// The Reverbox edition of the Shows follows releases of its own, signed with a key of its own, so that
// TECHO5's releases are never offered to it. The add-on catalog stays TECHO5's, with TECHO5's key
// (releaseKey).

// reverboxKey is the public half of the key Reverbox's releases are signed with.
var reverboxKey = "O+W5g4l/IhZ5hn9h2ayOLbXMpSfXsNK3YzT+MhoAVDM="

// manifestKey is the key a release's manifest has to be signed with.
var manifestKey = func() string { return reverboxKey }

// prereleaseFields are the fields a prerelease tail is ranked by. A test build is "-testN": its number
// is a field of its own, so that test10 is past test9.
func prereleaseFields(p string) []string {
	if n, ok := strings.CutPrefix(p, "test"); ok && n != "" {
		return []string{"test", n}
	}
	return strings.Split(p, ".")
}

// ErrNoRelease is the channel holding no release at all, which is no update for this device and not a
// failed check.
var ErrNoRelease = errors.New("update: no release is published for this device")

// noRelease is what a channel without a manifest comes to. An update source that lacks one is out of
// reach as before: the owner filled it.
func noRelease(src string, err error) error {
	if src == "" && errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrNoRelease, err)
	}
	return fromSource(src, err)
}

// NoRelease is whether a check failed only for there being no release to read.
func NoRelease(err error) bool { return errors.Is(err, ErrNoRelease) }

// NotForThisDevice is whether a release found carries nothing for this device. The releases are shared
// with other devices, and not every one has every device's files.
func NotForThisDevice(m Manifest) bool { return m.Version != "" && !m.Serves() }

// Stale is whether an offered release must not even be shown as the latest: an older one, which Home
// Assistant might otherwise offer to go back to.
func Stale(offered, running string) bool { return !Newer(offered, running) }
