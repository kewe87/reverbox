//go:build reverbox

package display

import "github.com/HuskerMinion/techo5/echod/internal/component"

// The screen's own tests look for every feature's rows (profile_reverbox_test.go turns this off).
func init() { component.ProfileShowsAll = true }
