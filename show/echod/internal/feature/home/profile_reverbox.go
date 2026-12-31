//go:build reverbox

package home

import "github.com/HuskerMinion/techo5/echod/internal/component"

// A change of what is in sight has the sources looked for at once: the weather ones are not while the
// weather is out of sight (Run).
func init() { component.ProfileChanged.Listen(func(struct{}) { Get().wake() }) }
