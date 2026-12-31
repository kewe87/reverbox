//go:build reverbox

package setup

import "net/http"

// The bridge for Amazon's Echo Wall Clock (feature/wallclock) is not in the Reverbox edition: no card
// and no forms.

func wallClockSection(http.ResponseWriter, string) {}
