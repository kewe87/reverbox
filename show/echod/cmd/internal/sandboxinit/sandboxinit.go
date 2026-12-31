// Package sandboxinit lets the daemon's binary be the builder of an add-on's box (lib/sandbox): run
// as sandbox.Arg0 it builds the box and runs the add-on's program in its place, and never becomes the
// daemon.
//
// The choice is made in this package's init, as cmd/internal/multicall's is and for the same reason:
// it runs before echod's own packages, which build their components in init.
package sandboxinit

import (
	"os"

	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
)

func init() {
	if len(os.Args) > 0 && os.Args[0] == sandbox.Arg0 {
		sandbox.ChildMain()
		os.Exit(126)
	}
}
