//go:build reverbox

package setup

import (
	"context"
	"net/http"
)

// The page does not set up Amazon's wake word engine in the Reverbox edition (vendorwake*.go in the
// original): the wake words card has no part for it, and there is no upload to cancel.

func vendorWakeOwnable() bool                           { return false }
func vendorWakeReaderReady() bool                       { return false }
func vendorWakeOfferable() bool                         { return false }
func vendorWakeOwnBlock(http.ResponseWriter, string)    {}
func vendorWakeReaderBlock(http.ResponseWriter, string) {}
func vendorWakeBlock(http.ResponseWriter, string)       {}

func (f *Feature) cancelVendorWakeTokenLocked(string) []context.CancelFunc { return nil }
func (f *Feature) cancelAllVendorWakeLocked() []context.CancelFunc         { return nil }
func callCancels([]context.CancelFunc)                                     {}
