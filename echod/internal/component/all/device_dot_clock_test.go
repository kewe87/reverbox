//go:build dot && !reverbox

package all

import "github.com/HuskerMinion/techo5/echod/internal/feature/clockdisplay"

// The clock display's entities are put up where the Echo Dot 4th gen with clock's readout is found at run
// time (feature/clockdisplay), on any Dot build. A test machine has none: the inventory is taken as on a
// unit that has one, so a clock display that stopped registering is caught.
func init() { clockdisplay.Here = func() bool { return true } }
