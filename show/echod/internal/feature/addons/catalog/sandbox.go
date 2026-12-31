package catalog

import (
	"errors"
	"fmt"
	"slices"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The levels of isolation and the networks an add-on can ask for.
const (
	SandboxCompatible = "compatible" // what every add-on gets that asks for nothing
	SandboxStrict     = "strict"     // for one that shows pages from elsewhere

	NetworkOpen          = ""               // the device's network as it is
	NetworkHomeAssistant = "home-assistant" // Home Assistant, the addresses its settings name, name lookups
	NetworkInternet      = "internet"       // the internet, and nothing of the home network
	NetworkNone          = "none"           // none at all
)

// Sandbox ("sandbox1") is what an add-on says it needs of its isolation (docs/addon-api.md). It can
// only narrow what the add-on gets: there is no way to ask for less than every add-on has.
type Sandbox struct {
	Level   string `json:"level,omitempty"`
	Network string `json:"network,omitempty"`
	// HostsFrom names the settings whose addresses it may reach with the network "home-assistant",
	// and PeersFrom the settings listing further machines its live pictures and sound come from.
	HostsFrom []string `json:"hosts_from,omitempty"`
	PeersFrom []string `json:"peers_from,omitempty"`
}

// maxSettingKeys bounds each of the two lists.
const maxSettingKeys = 8

func (s *Sandbox) valid(root bool) error {
	if s == nil {
		return nil
	}
	switch {
	case root:
		return errors.New(`addon.json: an add-on running as root is not isolated; leave "sandbox" out`)
	case s.Level != "" && s.Level != SandboxCompatible && s.Level != SandboxStrict:
		return fmt.Errorf("addon.json: the sandbox level %q is not %s or %s", s.Level, SandboxCompatible, SandboxStrict)
	case !slices.Contains([]string{NetworkOpen, NetworkHomeAssistant, NetworkInternet, NetworkNone}, s.Network):
		return fmt.Errorf("addon.json: the sandbox network %q is not %s, %s or %s", s.Network, NetworkHomeAssistant, NetworkInternet, NetworkNone)
	case s.Network != NetworkHomeAssistant && (len(s.HostsFrom) > 0 || len(s.PeersFrom) > 0):
		return fmt.Errorf(`addon.json: "hosts_from" and "peers_from" are for the sandbox network %s`, NetworkHomeAssistant)
	case len(s.HostsFrom) > maxSettingKeys || len(s.PeersFrom) > maxSettingKeys:
		return errors.New("addon.json: the sandbox names too many settings")
	}
	for _, k := range slices.Concat(s.HostsFrom, s.PeersFrom) {
		if k == "" {
			return errors.New("addon.json: the sandbox names an empty setting")
		}
	}
	return nil
}

func sameSandbox(a, b *Sandbox) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Level == b.Level && a.Network == b.Network && slices.Equal(a.HostsFrom, b.HostsFrom) && slices.Equal(a.PeersFrom, b.PeersFrom)
}

// sandboxFeatures is what a version with a sandbox requires.
func sandboxFeatures(s *Sandbox) []string {
	if s == nil {
		return nil
	}
	return []string{addonapi.LevelSandbox1}
}
