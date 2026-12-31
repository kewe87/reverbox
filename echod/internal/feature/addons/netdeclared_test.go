package addons

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func netManifest(id string, hosts []string, caps ...string) catalog.Manifest {
	return catalog.Manifest{ID: id, Capabilities: caps, NetHosts: hosts}
}

func TestRulesOfADeclaredNetwork(t *testing.T) {
	isolationWorld(t, map[string][]string{"api.example.com": {"203.0.113.10", "2001:db8:ffff::10"},
		"sly.example.com": {"192.168.77.40", "127.0.0.1", "203.0.113.20"}})
	rulesOf := func(man catalog.Manifest) netRules {
		i, _ := box(t, man)
		return i.rules()
	}

	// Nothing but the device: loopback, and no name server anywhere.
	r := rulesOf(netManifest("a", nil, addonapi.CapNetDevice))
	if !r.loopback || r.local || r.internet || len(r.allow) != 0 || len(r.dns) != 0 || !r.noLoopbackDNS {
		t.Errorf("net.device: %+v", r)
	}
	if got := said(r, false); !strings.HasSuffix(got, "-o lo -j RETURN") || !strings.Contains(got, "--dport 53 -j REJECT") {
		t.Errorf("net.device rules:\n%s", got)
	}

	// The home network and no internet.
	r = rulesOf(netManifest("a", nil, addonapi.CapNetLocal))
	if !r.loopback || !r.local || r.internet || len(r.dns) == 0 {
		t.Errorf("net.local: %+v", r)
	}
	if got := said(r, false); !strings.Contains(got, "-d 192.168.0.0/16 -j RETURN") || strings.Contains(got, "203.0.113") {
		t.Errorf("net.local rules:\n%s", got)
	}

	// The internet and neither the home network nor the device.
	r = rulesOf(netManifest("a", nil, addonapi.CapNetInternet))
	if r.loopback || r.local || !r.internet {
		t.Errorf("net.internet: %+v", r)
	}

	// A list is the only internet there is; a name that answers with an address of the home or the
	// device does not open it.
	r = rulesOf(netManifest("a", []string{"api.example.com:443", "sly.example.com"}, addonapi.CapNetInternet))
	if r.internet || r.loopback || r.local {
		t.Errorf("with a list: %+v", r)
	}
	got := said(r, false)
	for _, want := range []string{"-d 203.0.113.10 -p tcp --dport 443 -j RETURN", "-d 203.0.113.20 -p tcp --dport 1:65535 -j RETURN"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	for _, no := range []string{"192.168.77.40", "127.0.0.1"} {
		if strings.Contains(got, no) {
			t.Errorf("a name opened %s:\n%s", no, got)
		}
	}

	// A list none of which reads opens nothing, not everything.
	d := declaredNet(netManifest("a", []string{"192.168.1.1"}, addonapi.CapNetInternet))
	if d.internet {
		t.Errorf("a list that does not read is the whole internet: %+v", d)
	}

	// An add-on that says nothing is left as it was.
	i, _ := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	if got := i.m.isolationFor(record{}, catalog.Manifest{ID: "a"}, &cred{UID: 30005}, i.lf); got != nil {
		t.Errorf("an add-on that declares nothing is held: %+v", got.prof)
	}
}

// Where the declared network cannot be held, the add-on does not start, and says why.
func TestADeclaredNetworkThatCannotBeHeldDoesNotStart(t *testing.T) {
	isolationWorld(t, nil)
	was := ipv6There
	t.Cleanup(func() { ipv6There = was })
	ipv6There = func() bool { return true }
	for _, tool := range tools {
		i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
		tables.noOwner[tool] = true
		err := i.begin()
		if err == nil || !strings.Contains(err.Error(), "cannot be restricted") {
			t.Errorf("%s without rules by user: started (%v)", tool, err)
		}
		for _, other := range tools {
			if _, there := tables.chain(other, "RVB-NET-30005"); there {
				t.Errorf("%s without rules by user: %s is left with a chain", tool, other)
			}
		}
	}
	// A kernel without IPv6 has nothing to hold there.
	ipv6There = func() bool { return false }
	i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	tables.noOwner[tools[1]] = true
	if err := i.begin(); err != nil {
		t.Fatalf("without IPv6 at all: %v", err)
	}
	i.end()

	// Rules that will not go in at all: no start either.
	i, _ = box(t, netManifest("a", nil, addonapi.CapNetDevice))
	i.m.fw.run = func(string, ...string) error { return context.DeadlineExceeded }
	if err := i.begin(); err == nil {
		t.Error("with no rules going in it started")
	}
}

// Rules that were taken out and cannot be put back stop a program held by its declaration.
func TestADeclaredNetworkThatIsLostStopsTheProgram(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	if err := i.begin(); err != nil {
		t.Fatal(err)
	}
	defer i.end()
	stopped := 0
	stop := func() { stopped++ }
	i.stop.Store(&stop)
	i.stopUnheld()
	if stopped != 0 {
		t.Fatal("stopped while its rules hold")
	}
	tables.mu.Lock()
	tables.chains[tools[0]]["OUTPUT"] = nil
	tables.mu.Unlock()
	i.stopUnheld()
	i.stopUnheld()
	if stopped != 1 {
		t.Errorf("stopped %d times", stopped)
	}
}

// The supervisor starts an add-on that declares its network only behind its rules, takes them out with
// it, and does not start it where they cannot be put in.
func TestADeclaredAddonRunsBehindItsRules(t *testing.T) {
	for _, held := range []bool{true, false} {
		isolationWorld(t, nil)
		r := newRig(t)
		tables := newRuleTables()
		r.m.fw.run, r.m.fw.list, r.m.box = tables.run, tables.list, newBoxes()
		tables.noOwner[tools[0]] = !held
		v := r.version("techo5-plex", "0.1.0", nil)
		v.API, v.Capabilities, v.Ports, v.Requires = 1, []string{addonapi.CapNetDevice}, nil, []string{"api1", "net1"}
		m := r.assets.put("/techo5-plex/0.1.0/declared.json", manifestFor("techo5-plex", v))
		v.Manifest = &m
		r.serve(catalog.Catalog{Format: 2, Serial: 1, Addons: []catalog.Addon{entry("techo5-plex", v)}})
		r.run()
		if err := r.m.Install(context.Background(), "techo5-plex", "0.1.0", r.shown("techo5-plex", "0.1.0"), true); err != nil {
			t.Fatal(err)
		}
		chain := netChain + "30000"
		if held {
			r.waitState("techo5-plex", StateRunning)
			if _, there := tables.chain(tools[0], chain); !there {
				t.Error("it runs without its rules")
			}
		} else {
			eventually(t, "it to be refused", func() bool {
				s := r.state("techo5-plex")
				return s.State == StateRestarting || s.State == StateFailed || s.State == StateGaveUp
			})
			if n := r.procs.count(); n != 0 {
				t.Errorf("started %d times with its network unheld", n)
			}
		}
		r.stopRun()
		if _, there := tables.chain(tools[0], chain); there {
			t.Error("its rules stayed behind")
		}
	}
}

// The Echo 2's kernel has no REJECT target: what would be refused is dropped there, counted as
// refused all the same, and the add-on starts.
func TestWithoutTheRejectTargetItIsDropped(t *testing.T) {
	isolationWorld(t, nil)
	for _, caps := range [][]string{{addonapi.CapNetDevice}, {addonapi.CapNetInternet}} {
		i, tables := box(t, netManifest("a", nil, caps...))
		tables.noReject = true
		if err := i.begin(); err != nil {
			t.Fatalf("%v: %v", caps, err)
		}
		for _, tool := range tools {
			got, _ := tables.chain(tool, "RVB-NET-30005")
			all := strings.Join(got, "\n")
			if strings.Contains(all, "REJECT") || !strings.Contains(all, "-j DROP") {
				t.Errorf("%v %s:\n%s", caps, tool, all)
			}
		}
		i.end()
	}
	const list = `Chain RVB-NET-30005 (1 references)
    pkts      bytes target     prot opt in     out     source               destination
       3      180 RETURN     all  --  *      lo      0.0.0.0/0            0.0.0.0/0
       2      120 DROP       udp  --  *      lo      0.0.0.0/0            0.0.0.0/0
       5      300 REJECT     tcp  --  *      *       0.0.0.0/0            0.0.0.0/0`
	if n := countRejected(list); n != 7 {
		t.Errorf("counted %d", n)
	}
}

// A count that cannot be read is said to be missing, not taken for none, and a restriction switched off
// on the device is said to be off.
func TestWhatIsNotKnownOrNotHeldIsSaid(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	if err := i.begin(); err != nil {
		t.Fatal(err)
	}
	status := func() Status {
		s := Status{ID: "a"}
		i.m.netStatus(&s, i.man)
		return s
	}
	i.countRefused()
	if s := status(); s.Uncounted || s.NetOff {
		t.Errorf("counted and held: %+v", s)
	}
	i.m.fw.list = func(string, ...string) (string, error) { return "", errors.New("no table") }
	i.countRefused()
	if !status().Uncounted {
		t.Error("a count that failed is not said")
	}
	i.m.fw.list = tables.list
	i.countRefused()
	if status().Uncounted {
		t.Error("still said after a count that worked")
	}
	i.end()

	if err := os.WriteFile(offFile, []byte("all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !status().NetOff {
		t.Error("switched off and not running: not said")
	}
	if err := i.begin(); err != nil {
		t.Fatal(err)
	}
	defer i.end()
	if !status().NetOff {
		t.Error("switched off and running: not said")
	}
}

// A port is the home network's: what connects to it is answered. A declaration without net.local can
// have none, and an add-on given one anyway answers nothing.
func TestPortsNeedTheHomeNetworkWhenDeclared(t *testing.T) {
	isolationWorld(t, nil)
	ports := []catalog.Port{{Proto: "tcp", Port: 32500, Why: "control"}}
	for _, c := range []struct {
		caps []string
		want bool
	}{
		{nil, true},
		{[]string{addonapi.CapNetDevice}, false},
		{[]string{addonapi.CapNetInternet}, false},
		{[]string{addonapi.CapNetInternet, addonapi.CapNetDevice}, false},
		{[]string{addonapi.CapNetLocal}, true},
	} {
		if len(c.caps) > 0 {
			man := netManifest("a", nil, c.caps...)
			man.Ports = ports
			i, _ := box(t, man)
			if r := i.rules(); r.replies != c.want {
				t.Errorf("%v: replies %t", c.caps, r.replies)
			}
		}
		r2 := newRig(t)
		v := r2.version("techo5-plex", "0.1.0", nil)
		v.Ports, v.API, v.Capabilities = ports, 1, append([]string{addonapi.CapTimers}, c.caps...)
		v.Requires = []string{"api1"}
		if len(c.caps) > 0 {
			v.Requires = append(v.Requires, "net1")
		}
		m := r2.assets.put("/techo5-plex/0.1.0/addon.json", manifestFor("techo5-plex", v))
		v.Manifest = &m
		b, err := json.Marshal(catalog.Catalog{Format: 2, Serial: 1, Expires: r2.clock.Now().Add(time.Hour),
			Addons: []catalog.Addon{entry("techo5-plex", v)}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.Parse(b); (err == nil) != c.want {
			t.Errorf("catalog listing ports with %v: %v", c.caps, err)
		}
		if _, err := catalog.ParseManifest(manifestFor("techo5-plex", v)); (err == nil) != c.want {
			t.Errorf("addon.json with ports and %v: %v", c.caps, err)
		}
	}
}

// What the device fetches for an add-on is held to what its own connections are, and the renderer,
// which fetches whatever it is told, is for one that may reach everything.
func TestWhatTheDeviceMayFetchForIt(t *testing.T) {
	isolationWorld(t, nil)
	home, out := netip.MustParseAddr("192.168.1.9"), netip.MustParseAddr("203.0.113.7")
	ask := func(man catalog.Manifest, name string, ip netip.Addr, port int) bool {
		t.Helper()
		reach := FetchReach(man)
		if reach == nil {
			t.Fatalf("%v: no reach", man.Capabilities)
		}
		_, ok := reach(name, ip, port)
		return ok
	}
	if FetchReach(netManifest("a", nil)) != nil || !rendererToo(netManifest("a", nil)) {
		t.Error("one that declares nothing is held")
	}
	device := netManifest("a", nil, addonapi.CapNetDevice)
	if ask(device, "x.example", netip.Addr{}, 80) || ask(device, "192.168.1.9", home, 80) || ask(device, "x", out, 443) {
		t.Error("net.device has the device fetch for it")
	}
	local := netManifest("a", nil, addonapi.CapNetLocal)
	if !ask(local, "nas.example", home, 80) || ask(local, "x.example", out, 443) {
		t.Error("net.local: the home network and not the internet")
	}
	listed := netManifest("a", []string{"music.example:443"}, addonapi.CapNetInternet)
	if !ask(listed, "music.example", out, 443) || ask(listed, "music.example", out, 80) ||
		ask(listed, "x.example", netip.Addr{}, 443) || ask(listed, "music.example", home, 443) {
		t.Error("a list: its hosts, at their ports, and nothing of the home network")
	}
	all := netManifest("a", nil, addonapi.CapNetLocal, addonapi.CapNetInternet)
	if !ask(all, "x.example", out, 443) || !ask(all, "nas", home, 80) || ask(all, "self", netip.MustParseAddr("127.0.0.1"), 80) {
		t.Error("the whole network: everything but the device")
	}
	for _, c := range []struct {
		man  catalog.Manifest
		want bool
	}{{device, false}, {local, false}, {listed, false}, {netManifest("a", nil, addonapi.CapNetInternet), false}, {all, true}} {
		if got := rendererToo(c.man); got != c.want {
			t.Errorf("%v %v: renderer %t", c.man.Capabilities, c.man.NetHosts, got)
		}
		c.man.Capabilities = append(slices.Clone(c.man.Capabilities), addonapi.CapMedia)
		i, _ := box(t, c.man)
		if r := i.rules(); r.webPort != c.want {
			t.Errorf("%v: web port %t", c.man.Capabilities, r.webPort)
		}
	}
}
