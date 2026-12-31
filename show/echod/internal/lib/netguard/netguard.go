// Package netguard keeps a connection the daemon makes for somebody else's address off the device
// itself: loopback, its own addresses, link-local and multicast. The rule is applied to the address
// actually dialed, so it holds whatever the name was, whatever DNS answered and after any redirect.
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// Refused is whether a connection to ip is refused; a variable for the tests. An address that does not
// parse is refused too.
var Refused = func(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || OwnIP(ip)
}

// OwnIP is whether ip is one of the device's own addresses, read at each connection; not knowing them,
// every address is taken for its own.
var OwnIP = func(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// Rule is what else one fetch may connect to, beyond what Dialer refuses: name is the host dialed as it
// is written, ip and port where the connection goes. An error refuses it.
type Rule func(name string, ip netip.Addr, port int) error

type ruleKey struct{}

// WithRule has the connections made for ctx held to r as well (DialContext).
func WithRule(ctx context.Context, r Rule) context.Context {
	return context.WithValue(ctx, ruleKey{}, r)
}

// DialContext dials addr with d, held to ctx's rule when it has one: after the name is resolved, once
// per address tried, so it holds after a redirect too. A client that uses it for a fetch with a rule
// must not keep connections, or one made for another fetch is taken without being asked.
func DialContext(ctx context.Context, d *net.Dialer, network, addr string) (net.Conn, error) {
	r, _ := ctx.Value(ruleKey{}).(Rule)
	if r == nil {
		return d.DialContext(ctx, network, addr)
	}
	name, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	held, was := *d, d.Control
	held.Control = func(network, address string, c syscall.RawConn) error {
		if was != nil {
			if err := was(network, address, c); err != nil {
				return err
			}
		}
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return r(name, at.Addr().Unmap().WithZone(""), int(at.Port()))
	}
	return held.DialContext(ctx, network, addr)
}

// Dialer makes connections that are refused, as they are made, when Refused says so for the address
// dialed. Control runs after the name is resolved, once per address tried.
func Dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout: timeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if Refused(net.ParseIP(host)) {
				return fmt.Errorf("the device may not reach %s", host)
			}
			return nil
		},
	}
}
