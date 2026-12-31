//go:build !dot

package emptyroom

import "github.com/HuskerMinion/techo5/echod/internal/hardware/touch"

// followScreen counts a finger on the screen as somebody there.
func (r *Room) followScreen() {
	touch.Get().Down.Listen(func(bool) { r.Used() })
}
