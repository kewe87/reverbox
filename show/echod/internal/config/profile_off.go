//go:build !reverbox

package config

// defaultDeafInReplies: the wake word is heard while the device speaks.
const defaultDeafInReplies = false

// ProfileDefaults changes nothing without a profile (profile_reverbox.go).
func ProfileDefaults(*Config) {}

// adoptEdition changes nothing without a profile.
func (c *Config) adoptEdition() {}
