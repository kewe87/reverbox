package serve

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/netguard"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What the device fetches for an add-on (a media.play, a cover by its address) is not the add-on's own
// connection, so its firewall rules do not hold it. For one that declares its network, each such
// address is put to what it declared (Grant.Reach): before the request is taken, and again for every
// connection the device makes for it (FetchRule), so a redirect leads no further.

// lookupWithin bounds the look-up of an address's name before the request is answered.
const lookupWithin = 5 * time.Second

// lookupHost is a name's addresses; a variable for the tests.
var lookupHost = func(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
}

// netRefusal is a request refused for an address: already noted under the network right it lacks, so
// it is not noted again under the request's own.
type netRefusal struct{ e *addonapi.Error }

func (r netRefusal) Error() string { return r.e.Error() }
func (r netRefusal) Unwrap() error { return r.e }

// blocked notes that the device did not connect for add-on id: the right it lacks, and the address
// when one is known.
func (s *Server) blocked(id, right string, ip netip.Addr) {
	if s.Blocked == nil {
		return
	}
	target := ""
	if ip.IsValid() {
		target = ip.String()
	}
	s.Blocked(id, right, target)
}

// mayFetch is whether the device may fetch u for g's add-on, asked as the request comes in: by name
// first, so that a name it may not reach is not even looked up, then by every address the name has.
func (s *Server) mayFetch(ctx context.Context, g Grant, u *url.URL) error {
	if g.Reach == nil {
		return nil
	}
	name := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		port = 80
		if u.Scheme == "https" {
			port = 443
		}
	}
	refuse := func(right string, ip netip.Addr) error {
		s.blocked(g.ID, right, ip)
		return netRefusal{addonapi.Errorf(addonapi.CodeDenied,
			"the add-on's addon.json does not let the device reach %s for it: it needs %s (with net_hosts, the address listed there)", name, right)}
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(name); err == nil {
		ips = []netip.Addr{ip}
	} else {
		if right, ok := g.Reach(name, netip.Addr{}, port); !ok {
			return refuse(right, netip.Addr{})
		}
		ctx, cancel := context.WithTimeout(ctx, lookupWithin)
		defer cancel()
		ips, err = lookupHost(ctx, name)
		if err != nil || len(ips) == 0 {
			return addonapi.Errorf(addonapi.CodeUnavailable, "the name %s could not be looked up", name)
		}
	}
	for _, ip := range ips {
		ip = ip.Unmap().WithZone("")
		if right, ok := g.Reach(name, ip, port); !ok {
			return refuse(right, ip)
		}
	}
	return nil
}

// mayArt is mayFetch for a track's cover, asked once per address: a track is set again and again.
func (s *Server) mayArt(a *addon, art string) error {
	if art == "" || a.grant.Reach == nil {
		return nil
	}
	s.mu.Lock()
	known := art == a.artMay
	s.mu.Unlock()
	if known {
		return nil
	}
	u, err := url.Parse(art)
	if err != nil {
		return bad("art is not an address")
	}
	if err := s.mayFetch(a.ctx, a.grant, u); err != nil {
		return err
	}
	s.mu.Lock()
	a.artMay = art
	s.mu.Unlock()
	return nil
}

// FetchRule is what the device holds its connections for add-on id to (netguard.Rule), nil when the
// add-on declares nothing about its network. A refusal is noted.
func (s *Server) FetchRule(id string) netguard.Rule {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	a := s.addons[id]
	s.mu.Unlock()
	if a == nil || a.grant.Reach == nil {
		return nil
	}
	reach := a.grant.Reach
	return func(name string, ip netip.Addr, port int) error {
		name = strings.TrimSuffix(strings.ToLower(name), ".")
		if right, ok := reach(name, ip, port); !ok {
			s.blocked(id, right, ip)
			return fmt.Errorf("add-on %s may not reach %s without %s", id, name, right)
		}
		return nil
	}
}
