// Command echod is the EchoLocal agent that runs on the Echo Dot.
package main

import (
	"github.com/HuskerMinion/techo5/echod/internal/cli/echod"

	// Run as btbridge or ubiblock (a hard link to echod in the Echo Dots' root filesystems), echod is
	// that program instead: multicall's init runs it and exits before echod's own packages initialize.
	_ "github.com/HuskerMinion/techo5/echod/cmd/internal/multicall"
	// Run to start an add-on, echod builds the add-on's box instead, the same way.
	_ "github.com/HuskerMinion/techo5/echod/cmd/internal/sandboxinit"
)

func main() { echod.Execute() }
