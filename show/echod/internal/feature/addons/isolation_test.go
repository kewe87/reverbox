package addons

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/internal/feature/libraries"
	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// ruleTables is iptables as the isolation uses it: chains, renames and the jumps from OUTPUT.
type ruleTables struct {
	mu      sync.Mutex
	chains  map[string]map[string][]string
	noOwner map[string]bool // tools that do not take a match on the packet's owner
}

func newRuleTables() *ruleTables {
	t := &ruleTables{chains: map[string]map[string][]string{}, noOwner: map[string]bool{}}
	for _, tool := range tools {
		t.chains[tool] = map[string][]string{"OUTPUT": {"-o lo -j THE-IMAGE-FENCE"}, "INPUT": nil}
	}
	return t
}

func (t *ruleTables) run(tool string, args ...string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	cs := t.chains[tool]
	op, name, rest := args[0], args[1], args[2:]
	if op == "-I" && len(rest) > 0 && rest[0] == "1" {
		rest = rest[1:]
	}
	rule := strings.Join(rest, " ")
	rules, exists := cs[name]
	if !exists && op != "-N" {
		return errors.New("no chain " + name)
	}
	switch op {
	case "-N":
		if exists {
			return errors.New("chain exists")
		}
		cs[name] = []string{}
	case "-F":
		cs[name] = []string{}
	case "-X":
		for _, other := range cs {
			if slices.ContainsFunc(other, func(r string) bool { return strings.HasSuffix(r, "-j "+name) }) {
				return errors.New("chain in use")
			}
		}
		delete(cs, name)
	case "-E":
		delete(cs, name)
		cs[rest[0]] = rules
		for c, other := range cs {
			for n, r := range other {
				if before, ok := strings.CutSuffix(r, "-j "+name); ok {
					cs[c][n] = before + "-j " + rest[0]
				}
			}
		}
	case "-A":
		if t.noOwner[tool] && strings.Contains(rule, "--uid-owner") {
			return errors.New("iptables: No chain/target/match by that name.")
		}
		cs[name] = append(rules, rule)
	case "-I":
		cs[name] = append([]string{rule}, rules...)
	case "-C", "-D":
		i := slices.Index(rules, rule)
		if i < 0 {
			return errors.New("no such rule")
		}
		if op == "-D" {
			cs[name] = slices.Delete(rules, i, i+1)
		}
	default:
		return errors.New("unknown " + op)
	}
	return nil
}

func (t *ruleTables) list(tool string, args ...string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	if args[0] == "-S" {
		for name := range t.chains[tool] {
			b.WriteString("-N " + name + "\n")
		}
	}
	return b.String(), nil
}

func (t *ruleTables) chain(tool, name string) ([]string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.chains[tool][name]
	return slices.Clone(c), ok
}

// isolationWorld points the isolation's files and lookups at a test's own.
func isolationWorld(t *testing.T, names map[string][]string) string {
	t.Helper()
	dir := t.TempDir()
	oldRun, oldOff, oldResolv, oldHosts, oldEtc, oldLookup, oldNets := RunDir, offFile, resolvFile, hostsPath, etcDir, lookupHost, localNets
	t.Cleanup(func() {
		RunDir, offFile, resolvFile, hostsPath, etcDir, lookupHost, localNets = oldRun, oldOff, oldResolv, oldHosts, oldEtc, oldLookup, oldNets
	})
	RunDir = filepath.Join(dir, "run")
	offFile = filepath.Join(dir, "off")
	resolvFile = filepath.Join(dir, "resolv.conf")
	hostsPath = filepath.Join(dir, "hosts")
	etcDir = dir
	lookupHost = func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, a := range names[host] {
			out = append(out, netip.MustParseAddr(a))
		}
		if out == nil {
			return nil, errors.New("no such host")
		}
		return out, nil
	}
	localNets = func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("2001:db8:77::/64")} }
	if err := os.WriteFile(resolvFile, []byte("nameserver 192.168.77.1\nnameserver fd00:77::1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hostsPath, []byte("127.0.0.1 localhost\n10.9.9.9 ha.home.arpa other.home.arpa\n10.1.1.1 printer.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestProfileFor(t *testing.T) {
	pinnedBrowser := profileFor("reverbox-view", nil)
	if !pinnedBrowser.strict || pinnedBrowser.network != catalog.NetworkHomeAssistant {
		t.Errorf("the browser with nothing said: %+v", pinnedBrowser)
	}
	// What it says cannot loosen what is pinned for it, and can narrow it.
	for _, said := range []*catalog.Sandbox{{Level: catalog.SandboxCompatible}, {Network: catalog.NetworkInternet}, {}} {
		if p := profileFor("reverbox-view", said); !p.strict || p.network != catalog.NetworkHomeAssistant {
			t.Errorf("said %+v: %+v", said, p)
		}
	}
	if p := profileFor("reverbox-view", &catalog.Sandbox{Network: catalog.NetworkNone}); p.network != catalog.NetworkNone {
		t.Errorf("no network asked for: %+v", p)
	}
	for _, said := range []*catalog.Sandbox{nil, {Level: catalog.SandboxCompatible}, {Network: catalog.NetworkHomeAssistant}} {
		if p := profileFor("reverbox-youtube", said); !p.strict || p.network != catalog.NetworkInternet {
			t.Errorf("youtube, said %+v: %+v", said, p)
		}
	}
	if p := profileFor("techo5-spotify", nil);p.strict || p.network != catalog.NetworkOpen || p.level() != catalog.SandboxCompatible {
		t.Errorf("an add-on that says nothing: %+v", p)
	}
	if p := profileFor("a-viewer", &catalog.Sandbox{Level: catalog.SandboxStrict, Network: catalog.NetworkInternet}); !p.strict || p.network != catalog.NetworkInternet {
		t.Errorf("one that asks: %+v", p)
	}
}

// The path is written out here so the supervisor does not depend on the libraries.
func TestLibraryViewsPath(t *testing.T) {
	if libraryViews != libraries.DefaultViewsDir {
		t.Errorf("%s, and the libraries keep them in %s", libraryViews, libraries.DefaultViewsDir)
	}
}

func TestParsePageAndPeer(t *testing.T) {
	for in, want := range map[string]string{
		"homeassistant.local:8123/lovelace": "homeassistant.local 8123",
		"http://192.168.1.20":               "192.168.1.20 80",
		"https://HA.example.org/x":          "ha.example.org 443",
		"[fd00::5]:8123":                    "fd00::5 8123",
		"":                                  "", "ftp://x": "", "http://": "", "http://x:99999": "",
	} {
		got, ok := parsePage(in)
		s := ""
		if ok {
			s = got.host + " " + strconv.Itoa(got.lo)
		}
		if s != want {
			t.Errorf("parsePage(%q) = %q, want %q", in, s, want)
		}
	}
	for in, want := range map[string]target{
		"192.168.1.30":              {host: "192.168.1.30"},
		"cam.local:8555":            {host: "cam.local", lo: 8555, hi: 8555},
		"cam.local:20000-20100/udp": {host: "cam.local", lo: 20000, hi: 20100, proto: "udp"},
		"fd00::7":                   {host: "fd00::7"},
		"[fd00::7]:8555/tcp":        {host: "fd00::7", lo: 8555, hi: 8555, proto: "tcp"},
	} {
		if got, err := parsePeer(in); err != nil || got != want {
			t.Errorf("parsePeer(%q) = %+v, %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"192.168.1.0/24", "*", "", "cam:0", "cam:5-4", "cam:x", "cam/sctp", "a?b"} {
		if got, err := parsePeer(in); err == nil {
			t.Errorf("parsePeer(%q) = %+v, want it refused", in, got)
		}
	}
}

// box is an isolation on a fake device: a manager with fake iptables, an add-on folder, its settings.
func box(t *testing.T, prof boxProfile, man catalog.Manifest, settings, netAllow string) (*isolation, *ruleTables) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), man.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"settings.json": settings, "net.allow": netAllow} {
		if content != "" {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	tables := newRuleTables()
	m := newManager(t.TempDir(), newFakeClock(), tables.run)
	m.fw.list, m.box = tables.list, newBoxes()
	lf, err := openLog(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lf.Close() })
	return &isolation{m: m, id: man.ID, uid: 30005, prof: prof, man: man, dir: dir, bin: dir + "/bin", state: dir + "/state",
		lf: lf, found: map[string][]netip.Addr{}, poke: make(chan struct{}, 1)}, tables
}

func said(r netRules, v6 bool) string {
	var lines []string
	for _, rule := range r.rules(v6) {
		lines = append(lines, strings.Join(rule, " "))
	}
	return strings.Join(lines, "\n")
}

func TestRulesForHomeAssistant(t *testing.T) {
	isolationWorld(t, map[string][]string{"ha.home.arpa": {"192.168.77.10", "fd00:77::10"}, "cam.home.arpa": {"192.168.77.30"}})
	i, _ := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"},
		`{"address":"http://ha.home.arpa:8123/lovelace/0","camera_hosts":"cam.home.arpa"}`,
		"# the doorbell\n192.168.77.40:20000-20100/udp\n192.168.77.0/24\n")
	r, names := i.rules()
	want4 := `-d 192.168.77.1 -p udp --dport 53 -j RETURN
-d 192.168.77.1 -p tcp --dport 53 -j RETURN
-d 192.168.77.10 -p tcp --dport 8123 -j RETURN
-d 192.168.77.10 -p tcp --dport 8555 -j RETURN
-d 192.168.77.10 -p udp --dport 1024:65535 -j RETURN
-d 192.168.77.30 -p tcp --dport 8555 -j RETURN
-d 192.168.77.30 -p udp --dport 1024:65535 -j RETURN
-d 192.168.77.40 -p udp --dport 20000:20100 -j RETURN`
	if got := said(r, false); got != want4 {
		t.Errorf("IPv4:\n%s\nwant:\n%s", got, want4)
	}
	want6 := `-d fd00:77::1 -p udp --dport 53 -j RETURN
-d fd00:77::1 -p tcp --dport 53 -j RETURN
-d fd00:77::10 -p tcp --dport 8123 -j RETURN
-d fd00:77::10 -p tcp --dport 8555 -j RETURN
-d fd00:77::10 -p udp --dport 1024:65535 -j RETURN`
	if got := said(r, true); got != want6 {
		t.Errorf("IPv6:\n%s\nwant:\n%s", got, want6)
	}
	if r.internet || len(names) != 2 {
		t.Errorf("internet %t, names %v", r.internet, names)
	}

	// The names it was given are the ones the box resolves, to the addresses the rules are for.
	if err := os.MkdirAll(filepath.Join(RunDir, i.id, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := i.writeNames(names); err != nil {
		t.Fatal(err)
	}
	hosts, _ := os.ReadFile(filepath.Join(RunDir, i.id, "etc", "hosts"))
	wantHosts := "192.168.77.30\tcam.home.arpa\n192.168.77.10\tha.home.arpa\nfd00:77::10\tha.home.arpa\n127.0.0.1 localhost\n10.1.1.1 printer.local\n"
	if string(hosts) != wantHosts {
		t.Errorf("hosts:\n%q\nwant:\n%q", hosts, wantHosts)
	}
}

func TestRulesOfTheOtherKinds(t *testing.T) {
	isolationWorld(t, nil)
	// Allowing other sites opens the internet to the browser, never the home network.
	i, _ := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"},
		`{"address":"192.168.77.10:8123","allow_other_sites":true}`, "")
	r, _ := i.rules()
	if !r.internet || !slices.Contains(r.lan, netip.MustParsePrefix("2001:db8:77::/64")) {
		t.Errorf("other sites: internet %t, lan %v", r.internet, r.lan)
	}
	for _, p := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "127.0.0.0/8"} {
		if !slices.Contains(r.kept(false), netip.MustParsePrefix(p)) {
			t.Errorf("the internet includes %s", p)
		}
	}
	for _, p := range []string{"fc00::/7", "fe80::/10", "::1/128", "ff00::/8", "2001:db8:77::/64"} {
		if !slices.Contains(r.kept(true), netip.MustParsePrefix(p)) {
			t.Errorf("the internet includes %s", p)
		}
	}
	// Internet alone allows no address of its own.
	i, _ = box(t, boxProfile{network: catalog.NetworkInternet}, catalog.Manifest{ID: "tube"}, "", "")
	if r, _ = i.rules(); !r.internet || len(r.allow) != 0 {
		t.Errorf("internet: %+v", r)
	}
	// Ports of its own answer, and a media add-on reaches the device's renderer.
	i, _ = box(t, boxProfile{network: catalog.NetworkInternet},
		catalog.Manifest{ID: "p", Ports: []catalog.Port{{Proto: "tcp", Port: 32500}}, Capabilities: []string{addonapi.CapMedia}}, "", "")
	r, _ = i.rules()
	if !r.replies || !r.webPort {
		t.Errorf("replies %t, web port %t", r.replies, r.webPort)
	}
	// None is none: not even name lookups.
	i, _ = box(t, boxProfile{network: catalog.NetworkNone}, catalog.Manifest{ID: "n"}, "", "")
	if r, _ = i.rules(); said(r, false) != "" || r.internet {
		t.Errorf("none: %+v", r)
	}
}

func TestFenceChain(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"}, `{"address":"192.168.77.10:8123"}`, "")
	var sp spec
	if err := i.begin(&sp); err != nil {
		t.Fatal(err)
	}
	if sp.Box == nil || sp.Box.Root == nil || !sp.Box.Strict || sp.Box.NoIPv6 || sp.Box.NoNetwork {
		t.Fatalf("its box: %+v", sp.Box)
	}
	const jump = "-m owner --uid-owner 30005 -j RVB-NET-30005"
	for _, tool := range tools {
		out, _ := tables.chain(tool, "OUTPUT")
		if len(out) != 2 || out[0] != jump {
			t.Errorf("%s OUTPUT: %q", tool, out)
		}
		c, ok := tables.chain(tool, "RVB-NET-30005")
		if !ok || len(c) == 0 || c[len(c)-1] != "-j REJECT" {
			t.Errorf("%s: the chain does not end in a refusal: %q", tool, c)
		}
		for _, rule := range c {
			if strings.Contains(rule, "ACCEPT") {
				t.Errorf("%s: the chain accepts, which would pass the image's own fences: %q", tool, rule)
			}
		}
	}
	// A new address: the chain is replaced, and the jump stays one.
	if err := os.WriteFile(filepath.Join(i.dir, "settings.json"), []byte(`{"address":"192.168.77.11:8123"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := i.refresh(); err != nil {
		t.Fatal(err)
	}
	c, _ := tables.chain(tools[0], "RVB-NET-30005")
	out, _ := tables.chain(tools[0], "OUTPUT")
	if !slices.ContainsFunc(c, func(r string) bool { return strings.Contains(r, "192.168.77.11") }) ||
		slices.ContainsFunc(c, func(r string) bool { return strings.Contains(r, "192.168.77.10") }) || len(out) != 2 || out[0] != jump {
		t.Errorf("after the change: chain %q, OUTPUT %q", c, out)
	}
	// Something emptied OUTPUT, as a firewall script run again does: put back.
	tables.mu.Lock()
	tables.chains[tools[0]]["OUTPUT"] = nil
	tables.mu.Unlock()
	if err := i.refresh(); err != nil {
		t.Fatal(err)
	}
	if out, _ = tables.chain(tools[0], "OUTPUT"); len(out) != 1 || out[0] != jump {
		t.Errorf("the jump was not put back: %q", out)
	}
	i.end()
	for _, tool := range tools {
		if out, _ := tables.chain(tool, "OUTPUT"); slices.Contains(out, jump) {
			t.Errorf("%s: the jump is left: %q", tool, out)
		}
		for _, name := range []string{"RVB-NET-30005", "RVB-NEW-30005", netProbe} {
			if _, ok := tables.chain(tool, name); ok {
				t.Errorf("%s: %s is left", tool, name)
			}
		}
	}

	// What a daemon that went down left behind goes at the next start; other chains stay. A Panel has no
	// firewall to clean up (firewall.go, wasmHost).
	if wasmHost {
		return
	}
	for _, tool := range tools {
		_ = tables.run(tool, "-N", "RVB-NET-30007")
		_ = tables.run(tool, "-I", "OUTPUT", "1", "-m", "owner", "--uid-owner", "30007", "-j", "RVB-NET-30007")
		_ = tables.run(tool, "-N", "SOMEONES-OWN")
	}
	i.m.fw.unfenceAll()
	for _, tool := range tools {
		if _, ok := tables.chain(tool, "RVB-NET-30007"); ok {
			t.Errorf("%s: a left chain stays", tool)
		}
		if _, ok := tables.chain(tool, "SOMEONES-OWN"); !ok {
			t.Errorf("%s: somebody's chain was taken", tool)
		}
	}
}

func TestKernelWithoutRulesByUser(t *testing.T) {
	isolationWorld(t, nil)
	i, tables := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"}, "", "")
	tables.noOwner[tools[1]] = true
	var sp spec
	if err := i.begin(&sp); err != nil {
		t.Fatal(err)
	}
	if !sp.Box.NoIPv6 || len(i.missing) != 1 || !strings.Contains(i.missing[0], "IPv6") {
		t.Errorf("without IPv6 rules: NoIPv6 %t, missing %q", sp.Box.NoIPv6, i.missing)
	}
	i.boxed(sandbox.Report{})
	if st := i.m.box.states["reverbox-view"]; len(st.Missing) != 1 {
		t.Errorf("the security check is told %+v", st)
	}
	i.end()

	tables.noOwner[tools[0]] = true
	if err := i.begin(&sp); err != nil {
		t.Fatal(err)
	}
	if len(i.missing) != 2 || !strings.Contains(strings.Join(i.missing, ";"), "NOT restricted") {
		t.Errorf("without any: %q", i.missing)
	}
	i.end()
}

func TestSwitchedOff(t *testing.T) {
	dir := isolationWorld(t, nil)
	if switchedOff("reverbox-view") {
		t.Error("off with no file")
	}
	write := func(content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(offFile, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(offFile, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("other\nreverbox-view\n", 0o600)
	if !switchedOff("reverbox-view") || switchedOff("spotify") {
		t.Error("the listed one, and no other, is off")
	}
	write("all\n", 0o644)
	if !switchedOff("spotify") {
		t.Error("all is not all")
	}
	write("all\n", 0o666)
	if switchedOff("spotify") {
		t.Error("a file anybody can write switches it off")
	}
	if err := os.Remove(offFile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/target", []byte("all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"/target", offFile); err != nil {
		t.Fatal(err)
	}
	if switchedOff("spotify") {
		t.Error("a link switches it off")
	}

	// Switched off, a start is not boxed, says so, and the security check is told.
	if err := os.Remove(offFile); err != nil {
		t.Fatal(err)
	}
	write("reverbox-view", 0o600)
	i, tables := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"}, "", "")
	sp := spec{Box: &sandbox.Config{}}
	if err := i.begin(&sp); err != nil || sp.Box != nil {
		t.Errorf("begin: %v, box %+v", err, sp.Box)
	}
	if st := i.m.box.states["reverbox-view"]; !st.Off {
		t.Errorf("the security check is told %+v", st)
	}
	if out, _ := tables.chain(tools[0], "OUTPUT"); len(out) != 1 {
		t.Errorf("rules were put in all the same: %q", out)
	}
}

// An add-on whose box cannot be built is not started without it: it is tried again, given up on, and
// the card says why.
func TestNeverStartedWithoutItsBox(t *testing.T) {
	if wasmHost {
		t.Skip("a Panel builds no box: a wasm module is contained by the runtime")
	}
	r := newRig(t)
	isolationWorld(t, nil)
	v := r.version("reverbox-view", "0.1.0", nil)
	r.serve(catalog.Catalog{Format: 1, Serial: 1, Addons: []catalog.Addon{entry("reverbox-view", v)}})
	tables := newRuleTables()
	r.m.fw.run, r.m.fw.list, r.m.box = tables.run, tables.list, newBoxes()
	var mu sync.Mutex
	var started []spec
	start = func(sp spec) (process, error) {
		mu.Lock()
		defer mu.Unlock()
		started = append(started, sp)
		return nil, &sandbox.SetupError{Reason: "mounting its own /proc: operation not permitted"}
	}
	r.run()
	if err := r.m.Install(context.Background(), "reverbox-view", "0.1.0", r.shown("reverbox-view", "0.1.0"), true); err == nil {
		t.Log("installed; it then fails to start")
	}
	eventually(t, "giving up", func() bool {
		if r.state("reverbox-view").State == StateGaveUp || r.state("reverbox-view").State == "" {
			return true
		}
		r.clock.Advance(restartFirst)
		return false
	})
	mu.Lock()
	defer mu.Unlock()
	for n, sp := range started {
		if sp.Box == nil || sp.Box.Root == nil {
			t.Fatalf("start %d was without its box", n)
		}
	}
	if len(started) == 0 {
		t.Fatal("no start was tried")
	}
	s := r.state("reverbox-view")
	t.Logf("%d starts, state %q: %s", len(started), s.State, s.Problem)
	if s.State == StateGaveUp && !strings.Contains(s.Problem, "could not be isolated") {
		t.Errorf("the card does not say why: %q", s.Problem)
	}
	for _, tool := range tools {
		if out, _ := tables.chain(tool, "OUTPUT"); len(out) != 1 {
			t.Errorf("%s: rules left behind: %q", tool, out)
		}
	}
}
