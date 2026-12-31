//go:build reverbox

package setup

import "github.com/HuskerMinion/techo5/echod/internal/component"

// The page's own tests look for every feature's cards (profile_reverbox_test.go turns this off).
func init() { component.ProfileShowsAll = true }
