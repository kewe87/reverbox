//go:build !dot

package emptyroom

import (
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

// followScreen counts a finger on the screen as somebody there, and has the camera's news looked at as
// it comes.
func (r *Room) followScreen() {
	touch.Get().Down.Listen(func(bool) { r.Used() })
	presence.Get().Changed.Listen(func(struct{}) { r.poke() })
}

// cameraSees is whether the camera is watching and sees somebody near (feature/presence).
func cameraSees() bool { return presence.Present() }
