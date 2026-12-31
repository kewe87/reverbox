//go:build !reverbox || dot || spot || panel

package update

import "strings"

// What an edition with releases of its own changes (edition_reverbox.go). Every other build follows
// TECHO5's releases, signed with releaseKey.

// manifestKey is the key a release's manifest has to be signed with.
var manifestKey = func() string { return releaseKey }

// prereleaseFields are the fields a prerelease tail is ranked by.
func prereleaseFields(p string) []string { return strings.Split(p, ".") }

// noRelease is what a channel without a manifest comes to: the failure it is.
func noRelease(src string, err error) error { return fromSource(src, err) }

// NoRelease is whether a check failed only for there being no release to read. Never on this build.
func NoRelease(error) bool { return false }

// NotForThisDevice is whether a release found is to be said as carrying nothing for this device. This
// build says nothing of the kind.
func NotForThisDevice(Manifest) bool { return false }

// Stale is whether an offered release must not even be shown as the latest. Never on this build.
func Stale(_, _ string) bool { return false }
