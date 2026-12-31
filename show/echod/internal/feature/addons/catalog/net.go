package catalog

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// MaxNetHosts and maxNetHost bound what "net_hosts" lists: each is read out on the consent screen.
const (
	MaxNetHosts = 16
	maxNetHost  = 100
)

// NetHost is one address of "net_hosts": a name or an IP, with the port and protocol when given.
type NetHost struct {
	Host string
	// Port is 0 for every port, and Proto "" for both TCP and UDP.
	Port  int
	Proto string
}

// hostPattern is a host name in lowercase: labels of letters, digits and inner dashes.
var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// cgnat is the shared address space, which a tailnet uses: not the internet.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// ParseNetHost reads one address of "net_hosts": "example.org", "example.org:443",
// "[2606:4700::1]:443", each with /tcp or /udp after it when only that is meant. One machine, never a
// network or a pattern, and never an address of a home network, which is what net.local is for.
func ParseNetHost(s string) (NetHost, error) {
	var h NetHost
	if len(s) > maxNetHost {
		return h, fmt.Errorf("%q: too long", s)
	}
	rest, proto, slashed := strings.Cut(s, "/")
	if slashed {
		if proto != "tcp" && proto != "udp" {
			return h, fmt.Errorf("%q: after the slash comes tcp or udp (one machine, not a network)", s)
		}
		h.Proto = proto
	}
	host := rest
	if name, port, err := net.SplitHostPort(rest); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return h, fmt.Errorf("%q: not a port", s)
		}
		host, h.Port = name, n
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if a.Zone() != "" || !a.IsGlobalUnicast() || a.IsPrivate() || cgnat.Contains(a) || a.Is4In6() {
			return h, fmt.Errorf("%q: not an address on the internet (the home network is %s)", s, addonapi.CapNetLocal)
		}
		h.Host = a.String()
		return h, nil
	}
	if !hostPattern.MatchString(host) || host == "localhost" || !strings.ContainsAny(host, "abcdefghijklmnopqrstuvwxyz") {
		return h, fmt.Errorf("%q: not a host name in lowercase or an IP address", s)
	}
	h.Host = host
	return h, nil
}

// validNetHosts checks "net_hosts" against the capabilities it goes with.
func validNetHosts(caps, hosts []string) error {
	if len(hosts) == 0 {
		return nil
	}
	if !slices.Contains(caps, addonapi.CapNetInternet) {
		return fmt.Errorf(`"net_hosts" is listed only with the %s capability`, addonapi.CapNetInternet)
	}
	if len(hosts) > MaxNetHosts {
		return errors.New(`"net_hosts" lists too many addresses`)
	}
	for i, s := range hosts {
		if _, err := ParseNetHost(s); err != nil {
			return fmt.Errorf(`"net_hosts": %w`, err)
		}
		if slices.Contains(hosts[:i], s) {
			return fmt.Errorf(`"net_hosts" lists %q twice`, s)
		}
	}
	return nil
}

// validNetPorts checks the ports against the declaration: what connects to a port of its own is
// answered, so a port is the home network's, and one that declares less than that opens none.
func validNetPorts(caps []string, ports []Port) error {
	if len(ports) > 0 && addonapi.DeclaresNetwork(caps) && !slices.Contains(caps, addonapi.CapNetLocal) {
		return fmt.Errorf(`"ports" opens it to the home network: with a network declared it needs the %s capability`, addonapi.CapNetLocal)
	}
	return nil
}

// netReach is what an add-on reaches: what its declaration says, within what its sandbox leaves.
type netReach struct {
	declared                    bool
	device, local, ha, internet bool
	hosts                       []string // of the internet; none means all of it
}

func (a Asks) reach() netReach {
	r := netReach{declared: addonapi.DeclaresNetwork(a.Capabilities), device: true, local: true, internet: true}
	if r.declared {
		r.device = slices.Contains(a.Capabilities, addonapi.CapNetDevice)
		r.local = slices.Contains(a.Capabilities, addonapi.CapNetLocal)
		r.internet = slices.Contains(a.Capabilities, addonapi.CapNetInternet)
		r.hosts = a.NetHosts
	}
	switch a.Network {
	case NetworkNone:
		return netReach{declared: r.declared}
	case NetworkHomeAssistant:
		return netReach{declared: r.declared, ha: !r.declared || r.local || r.internet}
	case NetworkInternet:
		r.device, r.local = false, false
	}
	return r
}

// netMore is what a asks of the network beyond what was agreed to in before, in the words Asks.More
// says things in. An add-on agreed to with nothing declared and no sandbox around its network had all
// of it already, so declaring asks for nothing; one that stops declaring asks for all of it back, and
// one that was held to less, by its declaration or its sandbox, is asked about for whatever it gets.
func (a Asks) netMore(before Asks) []string {
	was, now := before.reach(), a.reach()
	if !was.declared && before.Network == NetworkOpen {
		return nil
	}
	if !now.declared && a.Network == NetworkOpen {
		return []string{"unrestricted network access"}
	}
	capability := func(c string) string { return "the " + c + " capability" }
	var more []string
	if now.device && !was.device && !was.local {
		more = append(more, capability(addonapi.CapNetDevice))
	}
	if now.local && !was.local {
		more = append(more, capability(addonapi.CapNetLocal))
	}
	if now.ha && !was.ha && !was.local {
		more = append(more, "network access to Home Assistant")
	}
	switch {
	case !now.internet || was.internet && len(was.hosts) == 0: // none, or it had all of it
	case len(now.hosts) == 0:
		more = append(more, "the whole internet")
	default:
		if !was.internet {
			more = append(more, capability(addonapi.CapNetInternet))
		}
		for _, h := range now.hosts {
			if !slices.Contains(was.hosts, h) {
				more = append(more, "the internet address "+h)
			}
		}
	}
	return more
}

// WithNetworkOf is a with the network of installed in place of its own: after an update what was
// agreed to of the network is what the version installed declares, not everything any version before
// it did, so that asking for more again asks again.
func (a Asks) WithNetworkOf(installed Asks) Asks {
	a.Capabilities = slices.DeleteFunc(slices.Clone(a.Capabilities), addonapi.IsNetCapability)
	for _, c := range installed.Capabilities {
		if addonapi.IsNetCapability(c) {
			a.Capabilities = append(a.Capabilities, c)
		}
	}
	a.NetHosts = slices.Clone(installed.NetHosts)
	return a
}
