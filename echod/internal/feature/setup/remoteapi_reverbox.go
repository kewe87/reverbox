//go:build reverbox

package setup

import "net/http"

// The remote API (feature/remote) is not in the Reverbox edition: no card, and no route that makes a
// key.

func remoteSection(http.ResponseWriter, string) {}
