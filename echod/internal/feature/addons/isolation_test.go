package addons

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
)

// ruleTables is iptables as the rules per user use it: chains, renames and the jumps from OUTPUT.
type ruleTables struct {
	mu       sync.Mutex
	chains   map[string]map[string][]string
	noOwner  map[string]bool // tools that do not take a match on the packet's owner
	noReject bool            // a kernel without the REJECT target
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
		if t.noReject && slices.Contains(rest, "REJECT") {
			return errors.New("no such target")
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

// isolationWorld points the files and lookups of the rules at a test's own.
func isolationWorld(t *testing.T, names map[string][]string) string {
	t.Helper()
	dir := t.TempDir()
	oldOff, oldResolv, oldLookup, oldNets := offFile, resolvFile, lookupHost, localNets
	t.Cleanup(func() { offFile, resolvFile, lookupHost, localNets = oldOff, oldResolv, oldLookup, oldNets })
	offFile = filepath.Join(dir, "off")
	resolvFile = filepath.Join(dir, "resolv.conf")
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
	return dir
}

// box is the hold on one add-on's network on a fake device: a manager with fake iptables. man declares
// its network.
func box(t *testing.T, man catalog.Manifest) (*isolation, *ruleTables) {
	t.Helper()
	tables := newRuleTables()
	m := newManager(t.TempDir(), newFakeClock(), tables.run)
	m.fw.list, m.box = tables.list, newBoxes()
	lf, err := openLog(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lf.Close() })
	return &isolation{m: m, id: man.ID, uid: 30005, prof: boxProfile{declared: declaredNet(man)}, man: man,
		lf: lf, found: map[string][]netip.Addr{}}, tables
}

func said(r netRules, v6 bool) string {
	var lines []string
	for _, rule := range r.rules(v6) {
		lines = append(lines, strings.Join(rule, " "))
	}
	return strings.Join(lines, "\n")
}
