//go:build reverbox

package tessera

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// Tessera is not in the Reverbox edition: no entities for the add-on to find, no layout kept or shown
// (dashboard.Modes does not offer it, and a saved Tessera dashboard is Off). The layout on disk is left
// where it is. What follows only satisfies the display's shared code.

// View is a layout as the screen would show it.
type View struct{}

// Changed never fires.
var Changed hook.Hook[struct{}]

// SetPanelSize takes the screen's size for a layout nobody sends.
func SetPanelSize(int, int) {}

// Current is that there is no layout.
func Current() (View, bool) { return View{}, false }

// Entities are the layout's, and there is none.
func Entities(string) []string { return nil }

// CallSecretReply is for a tile's keypad, which is never up.
func CallSecretReply(_, _ string, _ map[string]any, _ string, reply func(error)) { reply(nil) }
