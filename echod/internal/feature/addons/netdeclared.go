package addons

import (
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What an add-on declares of its network (net1) and how it is held to it: by a chain per user
// (netfence.go, isolation.go). An add-on that declares nothing is left as it was.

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

// netStatus is what s says of how the network is held.
func (m *Manager) netStatus(s *Status, man catalog.Manifest) {
	if m.box == nil || !addonapi.DeclaresNetwork(man.Capabilities) {
		return
	}
	st, ran := m.box.state(s.ID)
	s.NetOff = st.Off || !ran && switchedOff(s.ID)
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
// held to (rules), for one that declares its network. nil: it declares nothing.
// It answers with the zero ip for a name not looked up yet: whether any address of it could do.
func FetchReach(man catalog.Manifest) func(name string, ip netip.Addr, port int) (string, bool) {
	d := declaredNet(man)
	if d == nil {
		return nil
	}
	listed := func(name string, ip netip.Addr, port int) bool {
		return len(d.hosts) == 0 || slices.ContainsFunc(d.hosts, func(h catalog.NetHost) bool {
			return (h.Host == name || ip.IsValid() && h.Host == ip.String()) && (h.Port == 0 || h.Port == port) && h.Proto != "udp"
		})
	}
	return func(name string, ip netip.Addr, port int) (string, bool) {
		if !ip.IsValid() {
			// By the name alone: a home name needs net.local, and it could be one only if it has that.
			return addonapi.CapNetInternet, d.local || d.internet && listed(name, ip, port)
		}
		switch {
		case ip.IsLoopback() || ip.IsUnspecified():
			return addonapi.CapNetDevice, false
		case homeAddress(ip, localNets()):
			return addonapi.CapNetLocal, d.local
		}
		return addonapi.CapNetInternet, d.internet && listed(name, ip, port)
	}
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
func (i *isolation) allowHosts(r *netRules, hosts []catalog.NetHost) {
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
		}
	}
}

// declaredRules is the rules of an add-on that declares its network.
func (i *isolation) declaredRules(r *netRules, d *netDeclared) {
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
		i.allowHosts(r, d.hosts)
	}
}
