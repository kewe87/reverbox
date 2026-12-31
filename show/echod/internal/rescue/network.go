//go:build linux

package rescue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	station   = "wlan0"
	ap        = "p2p0" // the MT8163's second interface, once its driver is told (Guard.WakeAP)
	apAddress = "192.168.77.1"
	apMask    = "255.255.255.0"
)

// NetState is how the device can be reached.
type NetState int

const (
	NetSearch NetState = iota // looking for a network it knows
	NetHome                   // on a network
	NetAP                     // its own network is open
	NetNone                   // neither
)

// NetStatus is the network as the page shows it.
type NetStatus struct {
	State   NetState
	SSID    string
	Address string
	Names   []string // what the page is called on this network, without .local (mdns.go)
	Clients int
	Found   []Found
	// Failed is the name of the network a person gave that could not be joined.
	Failed string
	// Given is whether the network it is on is one a person just gave.
	Given bool
	// Unsaved is whether that network could not be kept: after a restart the device would not be on it.
	Unsaved bool
	// Lost is whether the network it is on does not answer just now; only after JoinFor is it given up.
	Lost bool
}

// Connection gets the device onto a network and keeps it reachable: a network it knows for up to JoinFor, or
// else one of its own, an open one. While nobody uses its own, the known ones are tried again every APFor.
type Connection struct {
	Host  Host
	Guard *Guard
	Log   *Log
	Light func(Light)
	Name  string // what this system is called (ReadName), on the page
	Wifi  string // what its own network is called, before the four digits (ReadNetworkName)

	// Busy is whether something is going on that must not lose its network, and Used whether somebody is at the
	// page on the device's own network. A phone that is only connected to it is neither.
	Busy, Used func() bool

	// Moved is called when the device joined a network a person gave.
	Moved func()

	// Serve answers DHCP and DNS on the device's own network until ctx ends.
	Serve func(ctx context.Context) error

	// Page puts the page on the device's own network until end is called.
	Page func(ctx context.Context) (end func(), err error)

	// Announce answers for the page's names on the network that was joined, until ctx ends.
	Announce func(ctx context.Context, address, name string, tell func([]string)) error

	// Online is called each time a network was joined.
	Online func()

	JoinFor, APFor, APStart, Poll time.Duration

	mu     sync.Mutex
	status NetStatus
	want   chan Network
	apAsk  chan struct{}
	procs  []Proc
	here   map[string]bool // the phones on the device's own network
}

// NewConnection is a Connection with the device's times.
func NewConnection(h Host, g *Guard, l *Log) *Connection {
	return &Connection{
		Host: h, Guard: g, Log: l, Name: ReadName(g.p), Wifi: ReadNetworkName(g.p),
		Light: func(Light) {}, Busy: func() bool { return false }, Used: func() bool { return false }, Moved: func() {},
		Serve: serveClients, Announce: announce, Online: func() {},
		Page:    func(context.Context) (func(), error) { return func() {}, nil },
		JoinFor: 3 * time.Minute, APFor: 10 * time.Minute, APStart: 20 * time.Second, Poll: time.Second,
		want: make(chan Network, 1), apAsk: make(chan struct{}, 1),
	}
}

// Status is how it stands now.
func (c *Connection) Status() NetStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.status
	s.Clients = len(c.here)
	s.Found = append([]Found(nil), s.Found...)
	return s
}

func (c *Connection) update(f func(*NetStatus)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.status)
}

// Join asks for a network a person gave. It is kept only once it was joined.
func (c *Connection) Join(n Network) error {
	if err := n.check(); err != nil {
		return err
	}
	c.Log.Name(n.SSID)
	c.Log.Secret(n.Password, pskOf(n.SSID, n.Password))
	select {
	case c.want <- n:
		c.update(func(s *NetStatus) { s.Failed = "" }) // what failed before says nothing about this try
		return nil
	default:
		return errors.New("rescue: another network is being joined")
	}
}

// Run keeps the device reachable until ctx ends.
func (c *Connection) Run(ctx context.Context) {
	defer c.stop()
	var given *Network
	back := false // a given network was not joined, and somebody waits for the device to come back
	for ctx.Err() == nil {
		networks := c.known()
		if given != nil {
			// Alone: beside an older entry of the same name, a wrong password would join all the same, with the
			// old one, and then be kept.
			networks = []saved{withPriority(given.saved())}
		}
		up, err := c.join(ctx, networks, given, given != nil || back)
		back = false
		if up {
			given = c.stay(ctx)
			continue
		} else if err != nil {
			slog.Warn("wifi: no network joined", "err", err)
		}
		if ctx.Err() != nil {
			return
		}
		if given != nil {
			c.update(func(s *NetStatus) { s.Failed = given.SSID })
			given, back = nil, true
			continue // to the known ones
		}
		// Where there is a screen, its own network opens only when a person asks for it (OpenAP); until
		// then it goes on looking for the networks it knows.
		if c.Guard.p.Screen != nil {
			n, asked := c.waitAsked(ctx)
			if !asked {
				given = n
				continue
			}
		}
		next, err := c.own(ctx, len(networks) > 0)
		if err != nil && ctx.Err() == nil {
			slog.Error("wifi: the device's own network did not open", "err", err)
			c.update(func(s *NetStatus) { s.State = NetNone })
			c.Light(LightFault)
			sleep(ctx, 10*c.Poll)
		}
		given = next
	}
}

// withPriority puts a network given just now before every other.
// OpenAP asks for the device's own network, which a device with a screen opens on no other occasion.
func (c *Connection) OpenAP() {
	select {
	case c.apAsk <- struct{}{}:
	default: // asked already
	}
}

// waitAsked waits a while for a network a person gave or for the own network to be asked for. Neither means
// another look for the known ones.
func (c *Connection) waitAsked(ctx context.Context) (given *Network, apAsked bool) {
	c.update(func(s *NetStatus) { s.State = NetNone })
	select {
	case <-ctx.Done():
		return nil, false
	case n := <-c.want:
		return &n, false
	case <-c.apAsk:
		return nil, true
	case <-time.After(30 * c.Poll):
		return nil, false
	}
}

func withPriority(s saved) saved {
	s.set("priority", "1000")
	return s
}

// known are the saved networks, with their keys kept out of the log.
func (c *Connection) known() []saved {
	n := knownNetworks(c.Guard.p)
	for _, s := range n {
		c.Log.Name(s.ssid())
		c.Log.Secret(s.secrets()...)
	}
	return n
}

// clear ends the supplicants and lease clients that are running, of this run or of one that crashed. Nothing
// else in this system starts any. The address goes as well: a lease client that is stopped leaves it, and on
// the next network it would pass for one that was given there.
func (c *Connection) clear(ctx context.Context) {
	c.stop()
	for _, name := range []string{"udhcpc", "wpa_supplicant"} {
		_, _ = c.Host.Run(ctx, "killall", name)
	}
	if _, err := c.Host.Run(ctx, "ifconfig", station, "0.0.0.0"); err != nil {
		slog.Warn("wifi: the address of the last network could not be taken off", "err", err)
	}
}

func (c *Connection) stop() {
	for i := len(c.procs) - 1; i >= 0; i-- {
		c.procs[i].Stop()
	}
	c.procs = nil
	c.mu.Lock()
	c.here = map[string]bool{}
	c.mu.Unlock()
}

func (c *Connection) start(name string, args []string, line func(string)) (Proc, error) {
	p, err := c.Host.Start(name, args, line)
	if err == nil {
		c.procs = append(c.procs, p)
	}
	return p, err
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// ask is wpa_cli, for the station's supplicant.
func (c *Connection) ask(ctx context.Context, cmd string) string {
	out, err := c.Host.Run(ctx, "wpa_cli", "-p", filepath.Join(c.Guard.p.Run, "wpa"), "-i", station, cmd)
	if err != nil {
		return ""
	}
	return out
}

// join tries the networks until one gives the device an address or JoinFor is over, half as long while somebody
// waits. With no networks, it only looks which are in reach, for the page to offer.
func (c *Connection) join(ctx context.Context, networks []saved, given *Network, waits bool) (bool, error) {
	c.Light(LightSearch)
	c.update(func(s *NetStatus) { s.State, s.SSID, s.Address, s.Names, s.Lost = NetSearch, "", "", nil, false })
	c.clear(ctx)
	if !exists(filepath.Join(c.Guard.p.Net, station)) {
		return false, fmt.Errorf("rescue: there is no %s", station)
	}
	ctrl, err := c.Guard.RunDir("wpa")
	if err != nil {
		return false, err
	}
	conf, err := c.Guard.PutRun("wpa.conf", []byte(configFor(ctrl, networks)), 0o600)
	if err != nil {
		return false, err
	}
	// What it prints names networks, so none of it is logged.
	sup, err := c.start("wpa_supplicant", []string{"-i", station, "-D", "nl80211", "-c", conf}, func(string) {})
	if err != nil {
		return false, err
	}

	limit := c.JoinFor
	switch {
	case len(networks) == 0:
		limit = min(limit, 10*c.Poll)
	case waits:
		limit /= 2 // somebody waits for the page to come back, often after a mistyped password
	}
	var lease Proc
	var leased time.Time
	everyone := !exists(filepath.Join(c.Guard.p.Data, dataUnicast))
	end := time.Now().Add(limit)
	for n := 0; time.Now().Before(end) && ctx.Err() == nil; n++ {
		if n%10 == 1 && lease == nil {
			c.ask(ctx, "scan")
		}
		if list := scanned(c.ask(ctx, "scan_results")); len(list) > 0 {
			for _, f := range list { // the neighbors' too: the kernel's log may have them
				c.Log.Name(f.SSID)
			}
			c.update(func(s *NetStatus) { s.Found = list })
		}
		at := statusOf(c.ask(ctx, "status"))
		if at["wpa_state"] == "COMPLETED" {
			// Some routers answer only a client that asks for it to everyone, some only one that does not
			// (techo5-dhcp-retry): with no address for a while, the other way.
			if lease != nil && at["ip_address"] == "" && time.Since(leased) > 30*c.Poll {
				lease.Stop()
				lease, everyone = nil, !everyone
			}
			if lease == nil {
				if lease, err = c.lease(everyone); err != nil {
					return false, err
				}
				leased = time.Now()
			}
			if at["ip_address"] != "" {
				c.joined(at, given)
				return true, nil
			}
		}
		select {
		case <-sup.Exited():
			return false, errors.New("rescue: wpa_supplicant stopped")
		case <-ctx.Done():
		case <-time.After(c.Poll):
		}
	}
	if len(networks) == 0 {
		return false, nil
	}
	return false, fmt.Errorf("rescue: none of %d known networks in %v", len(networks), limit)
}

func (c *Connection) joined(at map[string]string, given *Network) {
	name := unescape(at["ssid"])
	c.Light(LightReady)
	c.update(func(s *NetStatus) {
		s.State, s.SSID, s.Address = NetHome, name, at["ip_address"]
		if given != nil {
			s.Failed = "" // one that failed before stays said until another was joined
		}
		s.Given = given != nil
	})
	slog.Info("wifi: on a network", "address", at["ip_address"])
	done := c.Guard.Writable()
	defer done()
	if given != nil {
		err := c.Guard.keepNetwork(given.saved())
		if err != nil {
			slog.Warn("wifi: the network could not be kept", "err", err)
		}
		c.update(func(s *NetStatus) { s.Unsaved = err != nil })
		c.Moved()
	} else if err := c.Guard.copyNetworks(); err != nil {
		slog.Warn("wifi: the store's copy of the networks could not be written", "err", err)
	}
	c.Online()
}

// leaseScript is what udhcpc runs with each answer: the address, the route and the name servers.
const leaseScript = `#!/bin/sh
case "$1" in
deconfig)
	ifconfig "$interface" 0.0.0.0
	;;
bound | renew)
	ifconfig "$interface" "$ip" netmask "${subnet:-255.255.255.0}"
	if [ -n "$router" ]; then
		while route del default gw 0.0.0.0 dev "$interface" 2>/dev/null; do :; done
		route add default gw "${router%% *}" dev "$interface"
	fi
	[ -z "$dns" ] || for s in $dns; do echo "nameserver $s"; done > RESOLV
	;;
esac
`

func (c *Connection) lease(everyone bool) (Proc, error) {
	script, err := c.Guard.PutRun("udhcpc.sh", []byte(strings.ReplaceAll(leaseScript, "RESOLV", c.Guard.p.Resolv)), 0o700)
	if err != nil {
		return nil, err
	}
	args := []string{"-f", "-i", station, "-s", script, "-t", "8", "-T", "3", "-A", "5", "-x", "hostname:" + c.hostName()}
	if everyone {
		args = append(args, "-B")
	}
	return c.start("udhcpc", args, func(string) {})
}

// stay watches the network it is on, until it has been gone for JoinFor or a person gives another.
func (c *Connection) stay(ctx context.Context) *Network {
	c.openPort(ctx, "-i", station, "-p", "udp", "--dport", strconv.Itoa(mdnsPort))
	address, cancel, done := "", func() {}, make(chan struct{})
	close(done)
	answerFor := func(now string) {
		if now == address {
			return
		}
		cancel()
		<-done
		var nctx context.Context
		nctx, cancel = context.WithCancel(ctx)
		address, done = now, make(chan struct{})
		go func() { defer close(done); c.named(nctx, now) }()
	}
	defer func() { cancel(); <-done }()
	answerFor(c.Status().Address)
	last := time.Now()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case n := <-c.want:
			return &n
		case <-time.After(5 * c.Poll):
		}
		if at := statusOf(c.ask(ctx, "status")); at["wpa_state"] == "COMPLETED" && at["ip_address"] != "" {
			last = time.Now()
			c.update(func(s *NetStatus) { s.Address, s.Lost = at["ip_address"], false })
			answerFor(at["ip_address"])
		} else if time.Since(last) > c.JoinFor {
			slog.Warn("wifi: the network is gone")
			return nil
		} else {
			c.update(func(s *NetStatus) { s.Lost = true })
		}
	}
	return nil
}

// own opens the device's own network until a person gives another, or, with again, until nobody has used the
// page for APFor: then the known networks are tried once more.
func (c *Connection) own(ctx context.Context, again bool) (*Network, error) {
	c.clear(ctx)
	c.noForwarding(ctx)
	p := c.Guard.p
	ap := p.apInterface()
	if !exists(filepath.Join(p.Net, ap)) {
		if p.Screen != nil { // the package's script knows its boards' drivers
			if _, err := c.Host.Run(ctx, apScript, ap); err != nil {
				return nil, fmt.Errorf("rescue: the Wi-Fi driver made no %s: %w", ap, err)
			}
		} else if err := c.Guard.WakeAP(); err != nil {
			return nil, fmt.Errorf("rescue: the Wi-Fi driver did not take access point mode: %w", err)
		}
		for end := time.Now().Add(5 * c.Poll); !exists(filepath.Join(p.Net, ap)); sleep(ctx, c.Poll/10) {
			if time.Now().After(end) || ctx.Err() != nil {
				return nil, fmt.Errorf("rescue: the Wi-Fi driver made no %s", ap)
			}
		}
	}
	if b, _ := os.ReadFile(p.APFix); p.APFix != "" && strings.TrimSpace(string(b)) != "Y" {
		// A crash comes back to this system, and without this network there may be no way to it at all.
		slog.Warn("wifi: this kernel lacks the driver's access point fix; a Wi-Fi 6 phone may crash it")
	}
	name := apName(c.Wifi, c.mac())
	ctrl, err := c.Guard.RunDir("ap")
	if err != nil {
		return nil, err
	}
	conf, err := c.Guard.PutRun("ap.conf", []byte(apConfig(ctrl, name)), 0o600)
	if err != nil {
		return nil, err
	}
	up := make(chan struct{})
	var once sync.Once
	sup, err := c.start("wpa_supplicant", []string{"-i", ap, "-D", "nl80211", "-c", conf}, func(line string) {
		if strings.Contains(line, "AP-ENABLED") {
			once.Do(func() { close(up) })
		}
		c.phone(line)
	})
	if err != nil {
		return nil, err
	}
	defer c.stop()
	select {
	case <-up:
	case <-sup.Exited():
		return nil, errors.New("rescue: the access point's wpa_supplicant stopped")
	case <-time.After(c.APStart):
		return nil, errors.New("rescue: the access point did not come up")
	case <-ctx.Done():
		return nil, nil
	}
	if _, err := c.Host.Run(ctx, "ifconfig", ap, apAddress, "netmask", apMask, "up"); err != nil {
		return nil, err
	}
	for _, port := range []string{"67", "53"} {
		c.openPort(ctx, "-i", ap, "-p", "udp", "--dport", port)
	}
	// Before the first phone gets an address: a connection stays with the listener that took it.
	if end, err := c.Page(ctx); err != nil {
		slog.Warn("wifi: the page has no listener of its own on the device's network", "err", err)
	} else {
		defer end()
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- c.Serve(sctx) }()

	c.Light(LightAP)
	c.update(func(s *NetStatus) { s.State, s.SSID, s.Address = NetAP, name, apAddress })
	slog.Info("wifi: the device's own network is open", "name", name, "address", apAddress)
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil, nil
		case n := <-c.want:
			sleep(ctx, 2*c.Poll) // the page that asked for it is still on its way to the phone
			return &n, nil
		case <-sup.Exited():
			return nil, errors.New("rescue: the access point's wpa_supplicant stopped")
		case err := <-served:
			if ctx.Err() == nil {
				return nil, fmt.Errorf("rescue: answering the phones' DHCP: %w", err)
			}
		case <-time.After(c.Poll):
		}
		if c.Used() || c.Busy() {
			last = time.Now()
		}
		if again && time.Since(last) >= c.APFor {
			slog.Info("wifi: nobody at the page; trying the known ones again")
			return nil, nil
		}
	}
}

// phone keeps count of who is on the device's own network, by what the supplicant prints. The addresses are
// kept in memory only.
func (c *Connection) phone(line string) {
	for event, on := range map[string]bool{"AP-STA-CONNECTED ": true, "AP-STA-DISCONNECTED ": false} {
		_, rest, ok := strings.Cut(line, event)
		if !ok {
			continue
		}
		mac, _, _ := strings.Cut(rest, " ")
		c.mu.Lock()
		if c.here == nil {
			c.here = map[string]bool{}
		}
		if on {
			c.here[mac] = true
		} else {
			delete(c.here, mac)
		}
		c.mu.Unlock()
	}
}

// noForwarding has the kernel pass nothing from one interface to another, so that the open network leads
// nowhere. It is how this system starts; this says so again, and a kernel without the tool loses nothing.
func (c *Connection) noForwarding(ctx context.Context) {
	for _, tool := range []string{"iptables-legacy", "ip6tables-legacy"} {
		if _, err := c.Host.Run(ctx, tool, "-w", "-P", "FORWARD", "DROP"); err != nil {
			slog.Warn("wifi: forwarding could not be shut off in the firewall", "tool", tool, "err", err)
		}
	}
}

// openPort lets connections in past the firewall TECHO5's scripts may have put up, which knows nothing of
// this system. Without a firewall there is nothing to open, and no error either.
func (c *Connection) openPort(ctx context.Context, match ...string) {
	rule := append(append([]string{"INPUT"}, match...), "-j", "ACCEPT")
	if _, err := c.Host.Run(ctx, "iptables-legacy", append([]string{"-w", "-C"}, rule...)...); err == nil {
		return
	}
	_, _ = c.Host.Run(ctx, "iptables-legacy", append([]string{"-w", "-I"}, rule...)...)
}
