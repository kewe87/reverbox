package addonapi

import "slices"

// The network an add-on's own program may reach (net1) is declared as capabilities, so it is on the
// consent screen with the rest and an update that widens it asks again. The device holds the add-on's
// user to it in its firewall; no request of the API is behind any of them.
//
// An add-on that declares none of the three has said nothing about its network and is not narrowed by
// it, as every add-on was before net1. One that declares any is held to exactly what it declares.
const (
	// CapNetDevice is the device itself and nothing else: what listens on loopback.
	CapNetDevice = "net.device"
	// CapNetLocal is the home network (and the device itself).
	CapNetLocal = "net.local"
	// CapNetInternet is the internet, never the home network: all of it, or the addresses the manifest
	// and the catalog list in "net_hosts".
	CapNetInternet = "net.internet"
)

// LevelNet1 is the catalog requires level of a version that declares its network.
const LevelNet1 = "net1"

func init() { Capabilities = append(Capabilities, CapNetDevice, CapNetLocal, CapNetInternet) }

// IsNetCapability is whether c says something about the network the add-on may reach.
func IsNetCapability(c string) bool {
	return c == CapNetDevice || c == CapNetLocal || c == CapNetInternet
}

// DeclaresNetwork is whether caps say what network the add-on may reach.
func DeclaresNetwork(caps []string) bool { return slices.ContainsFunc(caps, IsNetCapability) }

// MicrophoneAndInternet is whether an add-on with caps can hear what is said and send it out of the
// home: it gets room audio or the words of what is said, and either declares the internet or says
// nothing about its network, which leaves it open (unless a sandbox closes it).
func MicrophoneAndInternet(caps []string) bool {
	if !slices.Contains(caps, CapMicListen) && !slices.Contains(caps, CapTalk) && !slices.Contains(caps, CapVoiceTranscripts) {
		return false
	}
	return !DeclaresNetwork(caps) || slices.Contains(caps, CapNetInternet)
}
