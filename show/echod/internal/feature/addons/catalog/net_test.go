package catalog

import (
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestParseNetHost(t *testing.T) {
	for s, want := range map[string]NetHost{
		"example.org":             {Host: "example.org"},
		"api.example.org:443":     {Host: "api.example.org", Port: 443},
		"example.org:53/udp":      {Host: "example.org", Port: 53, Proto: "udp"},
		"example.org/tcp":         {Host: "example.org", Proto: "tcp"},
		"203.0.113.10":            {Host: "203.0.113.10"},
		"[2606:4700::1111]:443":   {Host: "2606:4700::1111", Port: 443},
		"2606:4700::1111":         {Host: "2606:4700::1111"},
		"xn--bcher-kva.example":   {Host: "xn--bcher-kva.example"},
		"a-1.b2.example.org:8080": {Host: "a-1.b2.example.org", Port: 8080},
	} {
		if got, err := ParseNetHost(s); err != nil || got != want {
			t.Errorf("%q: %+v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "*", "*.example.org", "Example.org", "localhost", "example.org/24", "10.0.0.0/8",
		"192.168.1.10", "10.1.2.3:80", "127.0.0.1", "169.254.1.1", "100.64.0.1", "0.0.0.0", "224.0.0.1", "[::1]:80",
		"fd00::1", "fe80::1", "::ffff:192.168.1.1", "1234", "1.2.3", "example.org:0", "example.org:70000",
		"example.org:http", "https://example.org", "example.org/path", "user@example.org", "a b"} {
		if h, err := ParseNetHost(s); err == nil {
			t.Errorf("%q was taken: %+v", s, h)
		}
	}
}

func netVersion(hosts []string, caps ...string) Version {
	return Version{Version: "1", API: 1, Capabilities: caps, NetHosts: hosts}
}

func TestNetInACatalog(t *testing.T) {
	ok := netVersion([]string{"example.org:443"}, addonapi.CapNetInternet)
	if err := ok.validAPI(); err != nil {
		t.Error(err)
	}
	if !slices.Contains(ok.uses(), addonapi.LevelNet1) || !slices.Contains(Features, addonapi.LevelNet1) {
		t.Errorf("uses %q", ok.uses())
	}
	if slices.Contains((Version{}).uses(), addonapi.LevelNet1) {
		t.Error("a version that declares nothing needs net1")
	}
	many := make([]string, MaxNetHosts+1)
	for n := range many {
		many[n] = "h" + string(rune('a'+n)) + ".example.org"
	}
	for name, v := range map[string]Version{
		"hosts without the capability": netVersion([]string{"example.org"}, addonapi.CapNetLocal),
		"hosts alone":                  netVersion([]string{"example.org"}),
		"a home address":               netVersion([]string{"192.168.1.1"}, addonapi.CapNetInternet),
		"twice":                        netVersion([]string{"example.org", "example.org"}, addonapi.CapNetInternet),
		"too many":                     netVersion(many, addonapi.CapNetInternet),
	} {
		if v.validAPI() == nil {
			t.Errorf("%s was taken", name)
		}
	}
	man := Manifest{Capabilities: ok.Capabilities, NetHosts: []string{"other.example.org"}}
	if sameSet(man.NetHosts, ok.NetHosts) {
		t.Error("other hosts than the catalog's read as the same")
	}
}

func TestWhatAnUpdateAsksOfTheNetwork(t *testing.T) {
	const dev, local, internet = addonapi.CapNetDevice, addonapi.CapNetLocal, addonapi.CapNetInternet
	asks := func(hosts []string, caps ...string) Asks { return Asks{Capabilities: caps, NetHosts: hosts} }
	a, b := []string{"a.example.org"}, []string{"a.example.org", "b.example.org"}
	for _, c := range []struct {
		name        string
		before, now Asks
		want        []string
	}{
		{"nothing declared, then declared", asks(nil), asks(nil, internet, local), nil},
		{"declared, then nothing", asks(nil, dev), asks(nil), []string{"unrestricted network access"}},
		{"the same", asks(a, internet), asks(a, internet), nil},
		{"narrower", asks(nil, internet, local), asks(nil, dev), nil},
		{"the home network", asks(nil, dev), asks(nil, local), []string{"the net.local capability"}},
		{"the internet", asks(nil, dev), asks(a, dev, internet), []string{"the net.internet capability", "the internet address a.example.org"}},
		{"one address more", asks(a, internet), asks(b, internet), []string{"the internet address b.example.org"}},
		{"all of it", asks(a, internet), asks(nil, internet), []string{"the whole internet"}},
		{"a list after all of it", asks(nil, internet), asks(a, internet), nil},
		{"the device after the home network", asks(nil, local), asks(nil, dev), nil},
		{"the device beside the internet", asks(nil, internet), asks(nil, internet, dev), []string{"the net.device capability"}},
	} {
		if got := c.now.More(c.before); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		// Whatever is ordinary, more of the network is not.
		if len(c.want) > 0 && c.now.OnlyOrdinary(c.before, func(string) bool { return true }) {
			t.Errorf("%s: agreed to as ordinary", c.name)
		}
		if after := c.before.WithNetworkOf(c.now); len(c.now.More(after)) != 0 || !slices.Equal(after.NetHosts, c.now.NetHosts) {
			t.Errorf("%s: after the update %q is still asked", c.name, c.now.More(after))
		}
	}
	// Narrowed by one version, the next that widens asks again.
	agreed := asks(nil, internet).WithNetworkOf(asks(nil, dev))
	if got := asks(nil, internet).More(agreed); !slices.Equal(got, []string{"the whole internet"}) {
		t.Errorf("after narrowing: %q", got)
	}
}

// What the sandbox left of the network is part of what was agreed to: a version that drops it and
// declares, for the first time or not, is asked about.
func TestWhatOpeningASandboxAsks(t *testing.T) {
	const dev, local, internet = addonapi.CapNetDevice, addonapi.CapNetLocal, addonapi.CapNetInternet
	in := func(network string, caps ...string) Asks { return Asks{Network: network, Capabilities: caps} }
	whole := []string{"unrestricted network access"}
	for _, c := range []struct {
		name        string
		before, now Asks
		want        []string
	}{
		{"none, then both declared", in(NetworkNone), in(NetworkOpen, internet, local),
			[]string{"the net.local capability", "the whole internet"}},
		{"none, then open and silent", in(NetworkNone), in(NetworkOpen), whole},
		{"none, then none declared", in(NetworkNone), in(NetworkNone, local), nil},
		{"Home Assistant, then both declared", in(NetworkHomeAssistant), in(NetworkOpen, internet, local),
			[]string{"the net.local capability", "the whole internet"}},
		{"Home Assistant, then declared there", in(NetworkHomeAssistant), in(NetworkHomeAssistant, local), nil},
		{"the internet, then the home network", in(NetworkInternet), in(NetworkOpen, internet, local),
			[]string{"the net.local capability"}},
		{"the internet, then open and silent", in(NetworkInternet), in(NetworkOpen), whole},
		{"none, then Home Assistant", in(NetworkNone), in(NetworkHomeAssistant),
			[]string{"network access to Home Assistant"}},
		{"the device alone, then the sandbox internet", in(NetworkOpen, dev), in(NetworkInternet),
			[]string{"the whole internet"}},
		{"open and silent, then anything", in(NetworkOpen), in(NetworkOpen, internet, local), nil},
	} {
		if got := c.now.More(c.before); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if len(c.want) > 0 && c.now.OnlyOrdinary(c.before, func(string) bool { return true }) {
			t.Errorf("%s: agreed to as ordinary", c.name)
		}
	}
}
