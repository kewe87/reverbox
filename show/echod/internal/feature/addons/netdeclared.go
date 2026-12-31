package addons

import (
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What an add-on declares of its network (net1) and how it is held to it: by the same chain per user as
// an isolated add-on (netfence.go). A declaration only narrows. An add-on the firmware pins, or whose
// sandbox names a network, gets what both allow; any other gets what it declared. An add-on that
// declares nothing is left as it was.

// netDeclared is an add-on's net capabilities and "net_hosts".
type netDeclared struct {
	device, local, internet bool
	hosts                   []catalog.NetHost // none with internet: all of it
}

// declaredNet is what man says of its network, nil when it says nothing.
func declaredNet(man catalog.Manifest) *netDeclared {
	if !addonapi.DeclaresNetwork(man.Capabilities) {
		return nil
	}
	d := &netDeclared{
		device:   slices.Contains(man.Capabilities, addonapi.CapNetDevice),
		local:    slices.Contains(man.Capabilities, addonapi.CapNetLocal),
		internet: slices.Contains(man.Capabilities, addonapi.CapNetInternet),
	}
	for _, s := range man.NetHosts {
		h, err := catalog.ParseNetHost(s)
		if err != nil {
			continue // checked when the manifest was read; one that does not read opens nothing
		}
		d.hosts = append(d.hosts, h)
	}
	// A list none of which reads is a list of nothing, never the whole internet.
	if len(man.NetHosts) > 0 && len(d.hosts) == 0 {
		d.internet = false
	}
	return d
}

// SandboxNetwork is what add-on id's sandbox leaves of the network, said being what its addon.json or
// listing says of the sandbox: catalog.NetworkOpen when nothing narrows it.
func SandboxNetwork(id string, said *catalog.Sandbox) string { return profileFor(id, said).network }

// HearsAndReachesInternet is whether an add-on with caps, whose sandbox leaves it network, both gets
// what is said near the device and can send it to the internet: the warning of its own.
func HearsAndReachesInternet(caps []string, network string) bool {
	if network == catalog.NetworkNone || network == catalog.NetworkHomeAssistant {
		return false
	}
	return addonapi.MicrophoneAndInternet(caps)
}

// netStatus is what s says of how the network is held.
func (m *Manager) netStatus(s *Status, man catalog.Manifest) {
	s.Network = SandboxNetwork(s.ID, man.Sandbox)
	if m.box == nil {
		return
	}
	st, ran := m.box.state(s.ID)
	held := s.Network != catalog.NetworkOpen || addonapi.DeclaresNetwork(man.Capabilities)
	s.NetOff = held && (st.Off || !ran && switchedOff(s.ID))
	s.Uncounted = st.Uncounted
}

// rendererToo is whether man's add-on may drive the device's DLNA renderer, which fetches whatever
// address it is told and asks nobody about one from an add-on: one that declares nothing about its
// network, or the whole of it. Any other would have the device reach what it may not itself.
func rendererToo(man catalog.Manifest) bool {
	d := declaredNet(man)
	return d == nil || d.local && d.internet && len(d.hosts) == 0
}

// FetchReach is what the device may fetch for the add-on of man, the same as its own connections are
// held to (rules): for one that declares its network, within what its profile leaves (atHA says
// whether a name is Home Assistant's, for a profile that leaves only that). nil: it declares nothing.
// It answers with the zero ip for a name not looked up yet: whether any address of it could do.
func FetchReach(id string, man catalog.Manifest, atHA func(string) bool) func(name string, ip netip.Addr, port int) (string, bool) {
	d := declaredNet(man)
	if d == nil {
		return nil
	}
	network := profileFor(id, man.Sandbox).network
	listed := func(name string, ip netip.Addr, port int) bool {
		return len(d.hosts) == 0 || slices.ContainsFunc(d.hosts, func(h catalog.NetHost) bool {
			return (h.Host == name || ip.IsValid() && h.Host == ip.String()) && (h.Port == 0 || h.Port == port) && h.Proto != "udp"
		})
	}
	return func(name string, ip netip.Addr, port int) (string, bool) {
		if network == catalog.NetworkHomeAssistant && !atHA(name) {
			return addonapi.CapNetInternet, false
		}
		if network == catalog.NetworkNone {
			return addonapi.CapNetLocal, false
		}
		if !ip.IsValid() {
			// By the name alone: a home name needs net.local, and it could be one only if it has that.
			return addonapi.CapNetInternet, d.local || d.internet && listed(name, ip, port)
		}
		switch {
		case ip.IsLoopback() || ip.IsUnspecified():
			return addonapi.CapNetDevice, false
		case homeAddress(ip, localNets()):
			return addonapi.CapNetLocal, d.local && network != catalog.NetworkInternet
		}
		return addonapi.CapNetInternet, d.internet && listed(name, ip, port)
	}
}

// held is whether the add-on's network is restricted at all.
func (p boxProfile) held() bool { return p.network != catalog.NetworkOpen || p.declared != nil }

// networkName is the network as the security check is told of it.
func (p boxProfile) networkName() string {
	if p.network == catalog.NetworkOpen && p.declared != nil {
		return "declared"
	}
	return p.network
}

// ipv6There is whether this kernel does IPv6 at all; a variable, for tests.
var ipv6There = func() bool { _, err := os.Stat("/proc/net/if_inet6"); return err == nil }

// A listed internet host answers with other addresses from one lookup to the next, and the add-on's own
// lookup need not get the latest: each address stays open this long after it was last seen, and no more
// than hostMost of them.
const (
	hostKeep = time.Hour
	hostMost = 32
)

// recentAddrs is h's addresses, those seen within hostKeep.
func (i *isolation) recentAddrs(host string) []netip.Addr {
	now := i.m.clock.Now()
	if i.recent == nil {
		i.recent = map[string]map[netip.Addr]time.Time{}
	}
	seen := i.recent[host]
	if seen == nil {
		seen = map[netip.Addr]time.Time{}
		i.recent[host] = seen
	}
	for _, a := range i.resolve(host) {
		seen[a] = now
	}
	var out []netip.Addr
	for a, at := range seen {
		if now.Sub(at) > hostKeep {
			delete(seen, a)
			continue
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b netip.Addr) int {
		if c := seen[b].Compare(seen[a]); c != 0 {
			return c
		}
		return a.Compare(b)
	})
	if len(out) > hostMost {
		out = out[:hostMost]
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return out
}

// homeAddress is whether a is of a home network or the device, never the internet's.
func homeAddress(a netip.Addr, lan []netip.Prefix) bool {
	for _, p := range slices.Concat(homeNets, lan) {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// allowHosts opens the listed internet hosts in r. A name that answers with an address of the home
// network does not open the home network.
func (i *isolation) allowHosts(r *netRules, hosts []catalog.NetHost, names map[string][]netip.Addr) {
	lan := localNets()
	for _, h := range hosts {
		addrs := i.recentAddrs(h.Host)
		lo, hi := h.Port, h.Port
		if h.Port == 0 {
			lo, hi = 1, 65535
		}
		for _, a := range addrs {
			if a.IsUnspecified() || a.IsMulticast() || homeAddress(a, lan) {
				continue
			}
			for _, proto := range []string{"tcp", "udp"} {
				if h.Proto != "" && h.Proto != proto {
					continue
				}
				x := netAllow{addr: a, proto: proto, lo: lo, hi: hi}
				if !slices.Contains(r.allow, x) {
					r.allow = append(r.allow, x)
				}
			}
			if _, err := netip.ParseAddr(h.Host); err != nil {
				names[h.Host] = addrs
			}
		}
	}
}

// declaredRules is the rules of an add-on that only its declaration holds.
func (i *isolation) declaredRules(r *netRules, d *netDeclared, names map[string][]netip.Addr) {
	r.loopback = d.device || d.local
	r.local = d.local
	if !d.local && !d.internet {
		// Nothing but the device: not even a name lookup by way of a resolver on it.
		r.noLoopbackDNS = true
		return
	}
	r.dns = nameServers()
	r.lan = localNets()
	switch {
	case !d.internet:
	case len(d.hosts) == 0:
		r.internet = true
	default:
		i.allowHosts(r, d.hosts, names)
	}
}

// narrow takes out of a profile's rules what the declaration does not say too. It never adds anything
// the profile had not opened: only, where the profile opens the whole internet and the declaration lists
// hosts, those hosts in its place.
func (i *isolation) narrow(r *netRules, d *netDeclared, names map[string][]netip.Addr) {
	all := d.internet && len(d.hosts) == 0
	hosted := map[netip.Addr]bool{}
	if d.internet && !all {
		for _, h := range d.hosts {
			for _, a := range i.recentAddrs(h.Host) {
				hosted[a] = true
			}
		}
	}
	lan := localNets()
	r.allow = slices.DeleteFunc(r.allow, func(x netAllow) bool {
		if homeAddress(x.addr, lan) {
			return !d.local
		}
		return !d.internet || !all && !hosted[x.addr]
	})
	if r.internet && !all {
		r.internet, r.lan = false, nil
		if d.internet {
			i.allowHosts(r, d.hosts, names)
		}
	}
	if !d.local && !d.internet {
		r.dns = nil
	}
}
