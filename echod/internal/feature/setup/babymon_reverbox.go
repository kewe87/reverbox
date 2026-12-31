//go:build reverbox

package setup

import "net/http"

// The baby monitor (feature/babymon) is not in the Reverbox edition: no card and no forms.

func babySection(http.ResponseWriter, string) {}
