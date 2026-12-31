//go:build reverbox

package detect

import (
	"errors"
	"strings"
	"sync"

	"github.com/HuskerMinion/techo5/echod/internal/lib/wake"
)

// Amazon's wake word engine (vendor_backend.go in the original) is not in the Reverbox edition: no word
// of it is offered or run. A device saved with one listens for another word in its place
// (withoutNotSetUp), and the saved choice is left as it is.

var errVendorNotSetUp = errors.New("this edition does not carry Amazon's wake word engine")

func setVendorBuild(string)     {}
func vendorOfferable() bool     { return false }
func vendorWords() []wake.Model { return nil }
func vendorLocale() string      { return "" }
func awaitVendorStops()         {}

// vendorWhy and vendorDropReason are as in the original, for the code that reports a word given up on.
var vendorWhy sync.Map

func vendorDropReason(id string) (string, bool) {
	v, ok := vendorWhy.LoadAndDelete(id)
	if !ok {
		return "", false
	}
	return v.(string), true
}

// SetVendorLocale is for Amazon's engine, which is not here.
func (e *Engine) SetVendorLocale(string) {}

// vendorMissing marks the saved words of Amazon's engine as not set up, so that the device is not left
// without a wake word.
func vendorMissing(ids []string) []wake.Model {
	var out []wake.Model
	for _, id := range ids {
		if strings.HasPrefix(id, wake.VendorPrefix) {
			out = append(out, wake.Model{ID: id, Kind: wake.KindVendor, NotSetUp: true})
		}
	}
	return out
}

// noVendorBackend is never reached: no word of the vendor's kind is in the library.
type noVendorBackend struct{}

func newVendorBackend() backend { return noVendorBackend{} }

func (noVendorBackend) load(wake.Model) error                   { return errVendorNotSetUp }
func (noVendorBackend) unload(string)                           {}
func (noVendorBackend) feed([]int16) (map[string]float64, bool) { return nil, false }
func (noVendorBackend) failed() []string                        { return nil }
func (noVendorBackend) close()                                  {}
