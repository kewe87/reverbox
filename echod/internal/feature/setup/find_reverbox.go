//go:build reverbox

package setup

// What this edition does not carry is not a way to find the card that stays.
func init() { findKeywords["streaming"] = []string{"airplay", "dlna"} }
