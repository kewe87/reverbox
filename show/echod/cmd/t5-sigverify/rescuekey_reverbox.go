//go:build reverbox

package main

// Reverbox's releases, and so its rescue packages, are signed with internal/update's reverboxKey; a test holds
// the two equal.
func init() {
	if rescueKey == "" {
		rescueKey = "O+W5g4l/IhZ5hn9h2ayOLbXMpSfXsNK3YzT+MhoAVDM="
	}
}
