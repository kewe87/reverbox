//go:build reverbox

package echod

import (
	"errors"

	"github.com/spf13/cobra"
)

// The tools for Amazon's wake word engine are not in the Reverbox edition (vendorwake.go in the
// original). The names stay, hidden, so that a script that calls one is told why.

func noVendorWake(use string) *cobra.Command {
	return &cobra.Command{Use: use, Hidden: true, DisableFlagParsing: true, RunE: func(*cobra.Command, []string) error {
		return errors.New("this edition does not carry Amazon's wake word engine")
	}}
}

func newVendorWakeCmd() *cobra.Command      { return noVendorWake("vendor-wake") }
func newVendorWakeAdoptCmd() *cobra.Command { return noVendorWake("vendor-wake-adopt") }
func newVendorWakeTestCmd() *cobra.Command  { return noVendorWake("vendor-wake-test") }
