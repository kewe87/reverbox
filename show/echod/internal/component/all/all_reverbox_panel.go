//go:build reverbox && panel

// What the Reverbox edition's panel has beside all_reverbox.go's list: the app's own actions, and
// listening only while the screen is on.

package all

import (
	_ "github.com/HuskerMinion/techo5/echod/internal/feature/listengate"
	_ "github.com/HuskerMinion/techo5/echod/internal/feature/panelservice"
)
