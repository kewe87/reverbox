//go:build !reverbox

package detect

import (
	"github.com/HuskerMinion/techo5/echod/internal/feature/vendorwake"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wake"
)

// What detect.go asks of the unit's own Amazon engine, here so that a build without it can answer
// (vendor_reverbox.go).

func setVendorBuild(version string) { vendorwake.TECHO5Build = version }

func vendorOfferable() bool { return vendorwake.Offerable() }

var errVendorNotSetUp = vendorwake.ErrNotSetUp

// vendorMissing stands in for saved words no list holds; here the list is Amazon's own, or none.
func vendorMissing([]string) []wake.Model { return nil }

// vendorReplaced has nothing to say where the engine says itself why a word of its own does not listen.
func vendorReplaced([]string, []wake.Model) []string { return nil }
