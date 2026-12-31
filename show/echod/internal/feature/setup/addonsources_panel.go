//go:build panel

package setup

import (
	"net/http"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
)

// On a TECHO5 Panel there are no add-on sources to choose (addonsources.go): the Add-ons card draws none
// and names none.
func addonsSources(http.ResponseWriter, string, []addons.SourceState) {}

func addonInstalledFrom(http.ResponseWriter, addons.Source) {}

func addonOfferedFrom(http.ResponseWriter, addons.Listing) {}
