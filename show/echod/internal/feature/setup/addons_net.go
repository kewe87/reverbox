package setup

import (
	"fmt"
	"html"
	"net/http"
	"slices"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What the add-on cards say of the network an add-on may reach (net1).

// addonNoNetwork is a variable, for the tests.
var addonNoNetwork = addons.NoNetworkOfItsOwn

// addonMicWarning is the warning of its own for an add-on that hears the room and reaches the internet.
func addonMicWarning(w http.ResponseWriter, warn bool) {
	if !warn || addonNoNetwork() {
		return
	}
	fmt.Fprintf(w, `<div class="banner bad" style="margin-top:1rem"><strong>%s</strong></div>`,
		html.EscapeString(tr("web_addons_net_mic_warning")))
}

// addonUndeclared is what the cards say of an add-on that states no network access: what it can reach,
// which is all of it unless its sandbox leaves less.
func addonUndeclared(network string) string {
	switch network {
	case catalog.NetworkInternet:
		return tr("web_addons_net_undeclared_internet")
	case catalog.NetworkHomeAssistant:
		return tr("web_addons_net_undeclared_ha")
	case catalog.NetworkNone:
		return tr("web_addons_net_undeclared_none")
	}
	return tr("web_addons_net_undeclared")
}

// addonNetwork is what an installed add-on's card says of the network it may reach. With the
// restriction switched off on the device, it says that instead of what would hold.
func addonNetwork(w http.ResponseWriter, s addons.Status) {
	if addonNoNetwork() {
		return
	}
	switch {
	case s.NetOff:
		fmt.Fprintf(w, `<p class="note bad">%s</p>`, html.EscapeString(tr("web_addons_net_off")))
		addonMicWarning(w, addonapi.MicrophoneAndInternet(slices.DeleteFunc(slices.Clone(s.Capabilities), addonapi.IsNetCapability)))
		return
	case !addonapi.DeclaresNetwork(s.Capabilities):
		fmt.Fprintf(w, `<p class="note">%s</p>`, html.EscapeString(addonUndeclared(s.Network)))
	default:
		v := catalog.Version{Capabilities: s.Capabilities, NetHosts: s.NetHosts}
		for _, c := range addonapi.Capabilities {
			if addonapi.IsNetCapability(c) && slices.Contains(s.Capabilities, c) {
				fmt.Fprintf(w, `<p class="note">%s</p>`, html.EscapeString(capabilityLine(c, v)))
			}
		}
	}
	addonMicWarning(w, addons.HearsAndReachesInternet(s.Capabilities, s.Network))
}
