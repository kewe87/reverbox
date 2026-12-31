package addonhost

import "github.com/HuskerMinion/techo5/echod/internal/lib/hass"

// HomeAddress is where Home Assistant is, for the network rules of an isolated add-on that may reach
// it (addons.HomeAddresser). It says no more than that: no token.
func (h *Host) HomeAddress() string { return hass.Get().Address() }
