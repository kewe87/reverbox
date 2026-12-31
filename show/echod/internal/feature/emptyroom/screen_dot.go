//go:build dot

package emptyroom

// followScreen: the Dot has no screen.
func (r *Room) followScreen() {}

// cameraSees: nor a camera.
func cameraSees() bool { return false }
