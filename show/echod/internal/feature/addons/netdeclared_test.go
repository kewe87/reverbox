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
	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func netManifest(id string, hosts []string, caps ...string) catalog.Manifest {
	return catalog.Manifest{ID: id, Capabilities: caps, NetHosts: hosts}
}

// declaredBox is an add-on's isolation as isolationFor makes its profile.
func declaredBox(t *testing.T, man catalog.Manifest, settings string) (*isolation, *ruleTables) {
	t.Helper()
	prof := profileFor(man.ID, man.Sandbox)
	prof.declared = declaredNet(man)
	return box(t, prof, man, settings, "")
}

func TestRulesOfADeclaredNetwork(t *testing.T) {
	isolationWorld(t, map[string][]string{"api.example.com": {"203.0.113.10", "2001:db8:ffff::10"},
		"sly.example.com": {"192.168.77.40", "127.0.0.1", "203.0.113.20"}})
	rulesOf := func(man catalog.Manifest) netRules {
		i, _ := declaredBox(t, man, "")
		r, _ := i.rules()
		return r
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
	i, tables := declaredBox(t, catalog.Manifest{ID: "a"}, "")
	var sp spec
	if err := i.begin(&sp); err != nil {
		t.Fatal(err)
	}
	defer i.end()
	if _, there := tables.chain(tools[0], "RVB-NET-30005"); there || i.prof.networkName() != catalog.NetworkOpen {
		t.Error("an add-on that declares nothing got rules")
	}
}

// A manifest can only take from the firmware's pinned profiles, whatever it declares.
func TestADeclarationNeverWidensAPinnedProfile(t *testing.T) {
	isolationWorld(t, map[string][]string{"api.example.com": {"203.0.113.10"}})
	const settings = `{"address":"192.168.77.10:8123"}`
	all := []string{addonapi.CapNetDevice, addonapi.CapNetLocal, addonapi.CapNetInternet}
	if len(pinned) == 0 {
		t.Fatal("nothing is pinned")
	}
	for id := range pinned {
		bare, _ := box(t, profileFor(id, nil), catalog.Manifest{ID: id}, settings, "")
		was, _ := bare.rules()
		i, _ := declaredBox(t, netManifest(id, nil, all...), settings)
		now, _ := i.rules()
		for _, v6 := range []bool{false, true} {
			if a, b := said(was, v6), said(now, v6); a != b {
				t.Errorf("pinned %s declaring everything, IPv6 %t:\n%s\nwas:\n%s", id, v6, b, a)
			}
		}
		if now.internet != was.internet || now.loopback || now.local {
			t.Errorf("%s: internet %t (was %t), loopback %t, local %t", id, now.internet, was.internet, now.loopback, now.local)
		}
	}

	// And it narrows: the browser that declares the device alone gets no Home Assistant, and one that
	// declares a list gets the list where it had all of the internet.
	i, _ := declaredBox(t, netManifest("reverbox-view", nil, addonapi.CapNetDevice), settings)
	if r, _ := i.rules(); len(r.allow) != 0 || len(r.dns) != 0 || r.internet || r.loopback {
		t.Errorf("the browser declaring the device alone: %+v", r)
	}
	i, _ = declaredBox(t, netManifest("reverbox-view", []string{"api.example.com:443"}, addonapi.CapNetInternet),
		`{"address":"192.168.77.10:8123","allow_other_sites":true}`)
	r, _ := i.rules()
	if r.internet || slices.ContainsFunc(r.allow, func(x netAllow) bool { return x.addr == netip.MustParseAddr("192.168.77.10") }) ||
		!strings.Contains(said(r, false), "-d 203.0.113.10 -p tcp --dport 443 -j RETURN") {
		t.Errorf("the browser with a list: %+v\n%s", r, said(r, false))
	}
}

// Where the declared network cannot be held, the add-on does not start, and says why.
func TestADeclaredNetworkThatCannotBeHeldDoesNotStart(t *testing.T) {
	isolationWorld(t, nil)
	was := ipv6There
	t.Cleanup(func() { ipv6There = was })
	ipv6There = func() bool { return true }
	for _, tool := range tools {
		i, tables := declaredBox(t, netManifest("a", nil, addonapi.CapNetDevice), "")
		tables.noOwner[tool] = true
		var sp spec
		err := i.begin(&sp)
		if err == nil || !strings.Contains(err.Error(), "cannot be restricted") || sp.Box != nil {
			t.Errorf("%s without rules by user: started (%v, box %+v)", tool, err, sp.Box)
		}
		for _, other := range tools {
			if _, there := tables.chain(other, "RVB-NET-30005"); there {
				t.Errorf("%s without rules by user: %s is left with a chain", tool, other)
			}
		}
	}
	// A kernel without IPv6 has nothing to hold there.
	ipv6There = func() bool { return false }
	i, tables := declaredBox(t, netManifest("a", nil, addonapi.CapNetDevice), "")
	tables.noOwner[tools[1]] = true
	var sp spec
	if err := i.begin(&sp); err != nil || sp.Box == nil || !sp.Box.NoIPv6 {
		t.Fatalf("without IPv6 at all: %v, %+v", err, sp.Box)
	}
	i.end()

	// Rules that will not go in at all: no start either.
	i, _ = declaredBox(t, netManifest("a", nil, addonapi.CapNetDevice), "")
	i.m.fw.run = func(string, ...string) error { return context.DeadlineExceeded }
	if err := i.begin(&sp); err == nil || sp.Box != nil {
		t.Errorf("with no rules going in it started: %v, %+v", err, sp.Box)
	}
}

// Rules that were taken out and cannot be put back stop a program held by its declaration.
func TestADeclaredNetworkThatIsLostStopsTheProgram(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := declaredBox(t, netManifest("a", nil, addonapi.CapNetDevice), "")
	var sp spec
	if err := i.begin(&sp); err != nil {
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

// A count that cannot be read is said to be missing, not taken for none, and a restriction switched off
// on the device is said to be off.
func TestWhatIsNotKnownOrNotHeldIsSaid(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := declaredBox(t, netManifest("a", nil, addonapi.CapNetDevice), "")
	var sp spec
	if err := i.begin(&sp); err != nil {
		t.Fatal(err)
	}
	i.boxed(sandbox.Report{})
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
	if err := i.begin(&sp); err != nil {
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
		man := netManifest("a", nil, c.caps...)
		man.Ports = ports
		i, _ := declaredBox(t, man, "")
		r, _ := i.rules()
		if len(c.caps) > 0 && r.replies != c.want {
			t.Errorf("%v: replies %t", c.caps, r.replies)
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

// An add-on that had no network, by its sandbox, is not given all of it by a version that drops the
// sandbox and declares for the first time: the owner is asked, whoever presses Install.
func TestAnUpdateOpeningItsSandboxAsks(t *testing.T) {
	r := newRig(t)
	version := func(ver string, box *catalog.Sandbox, caps ...string) catalog.Version {
		v := r.version("techo5-plex", ver, nil)
		v.Ports, v.API, v.Capabilities, v.Sandbox = nil, 1, caps, box
		v.Requires = []string{"api1"}
		if box != nil {
			v.Requires = append(v.Requires, "sandbox1")
		}
		if addonapi.DeclaresNetwork(caps) {
			v.Requires = append(v.Requires, "net1")
		}
		m := r.assets.put("/techo5-plex/"+ver+"/addon.json", manifestFor("techo5-plex", v))
		v.Manifest = &m
		return v
	}
	v1 := version("0.1.0", &catalog.Sandbox{Network: catalog.NetworkNone}, addonapi.CapTimers)
	r.serve(catalog.Catalog{Format: 2, Serial: 1, Addons: []catalog.Addon{entry("techo5-plex", v1)}})
	r.run()
	if err := r.m.Install(context.Background(), "techo5-plex", "0.1.0", r.shown("techo5-plex", "0.1.0"), true); err != nil {
		t.Fatal(err)
	}
	v2 := version("0.2.0", nil, addonapi.CapTimers, addonapi.CapNetLocal, addonapi.CapNetInternet)
	r.serve(catalog.Catalog{Format: 2, Serial: 2, Addons: []catalog.Addon{entry("techo5-plex", v1, v2)}})
	if err := r.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := r.state("techo5-plex")
	want := []string{"the net.local capability", "the whole internet"}
	if s.Update == nil || !slices.Equal(s.Update.More, want) || s.Update.Ordinary || s.Update.ByHA {
		t.Fatalf("offered: %+v", s.Update)
	}
	if err := r.m.Update(context.Background(), "techo5-plex", s.Update.Shown, false, false); !errors.Is(err, ErrNotAgreed) {
		t.Errorf("without the box: %v", err)
	}
}

// What the device fetches for an add-on is held to what its own connections are, and the renderer,
// which fetches whatever it is told, is for one that may reach everything.
func TestWhatTheDeviceMayFetchForIt(t *testing.T) {
	isolationWorld(t, nil)
	home, out := netip.MustParseAddr("192.168.1.9"), netip.MustParseAddr("203.0.113.7")
	ha := func(name string) bool { return name == "ha.example" }
	ask := func(man catalog.Manifest, name string, ip netip.Addr, port int) bool {
		t.Helper()
		reach := FetchReach(man.ID, man, ha)
		if reach == nil {
			t.Fatalf("%v: no reach", man.Capabilities)
		}
		_, ok := reach(name, ip, port)
		return ok
	}
	if FetchReach("a", netManifest("a", nil), ha) != nil || !rendererToo(netManifest("a", nil)) {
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
	// A profile that leaves less than the declaration says leaves less here too.
	shut := netManifest("a", nil, addonapi.CapNetInternet)
	shut.Sandbox = &catalog.Sandbox{Network: catalog.NetworkNone}
	if ask(shut, "x.example", out, 443) {
		t.Error("sandbox none: fetched")
	}
	for _, c := range []struct {
		man  catalog.Manifest
		want bool
	}{{device, false}, {local, false}, {listed, false}, {netManifest("a", nil, addonapi.CapNetInternet), false}, {all, true}} {
		if got := rendererToo(c.man); got != c.want {
			t.Errorf("%v %v: renderer %t", c.man.Capabilities, c.man.NetHosts, got)
		}
		c.man.Capabilities = append(slices.Clone(c.man.Capabilities), addonapi.CapMedia)
		i, _ := declaredBox(t, c.man, "")
		if r, _ := i.rules(); r.webPort != c.want {
			t.Errorf("%v: web port %t", c.man.Capabilities, r.webPort)
		}
	}
}
