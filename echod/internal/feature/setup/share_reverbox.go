//go:build reverbox

package setup

import "net/http"

// Settings sharing between devices (feature/share) is not in the Reverbox edition: there is no card for
// it, no row under the other cards' settings, and no route that takes its forms.

var alsoOnCards = map[string][]string{}

var alsoOnSaid alsoOnStore

type alsoOnStore struct{}

func (*alsoOnStore) drop(string) {}

// checked is a box's attribute, which share.go holds in the original.
func checked(b bool) string {
	if b {
		return " checked"
	}
	return ""
}

func alsoOnRow(http.ResponseWriter, string, string) {}

func alsoOnSave(*http.Request, string, string) {}

func shareSection(http.ResponseWriter, string) {}

func devicesSection(http.ResponseWriter, string) {}
