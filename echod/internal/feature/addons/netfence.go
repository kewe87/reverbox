package addons

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Where an isolated add-on may connect to: a chain of the daemon's own per add-on, which everything
// its user sends goes through. What is allowed returns to OUTPUT, so it never passes anything the
// image's own fences refuse (TECHO5-ADDON-LO); everything else is refused and counted.

const (
	// netChain holds an add-on's rules; netChainNew is the one being filled beside it.
	netChain    = "RVB-NET-"
	netChainNew = "RVB-NEW-"
	netProbe    = "RVB-PROBE"
)

// listTool is one iptables command's output; a variable, for tests.
var listTool = func(tool string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, tool, append([]string{"-w"}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", tool, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// netAllow is one destination an add-on may reach: one machine, one protocol, a port or a range.
type netAllow struct {
	addr   netip.Addr
	proto  string
	lo, hi int
}

func (a netAllow) String() string {
	ports := strconv.Itoa(a.lo)
	if a.hi != a.lo {
		ports += "-" + strconv.Itoa(a.hi)
	}
	return a.proto + " " + netip.AddrPortFrom(a.addr, 0).Addr().String() + " port " + ports
}

// netRules is what one add-on's chain lets through.
type netRules struct {
	allow []netAllow
	dns   []netip.Addr   // the name servers, port 53 only
	lan   []netip.Prefix // the networks the device is on, which "internet" does not reach
	// internet lets through everything that is not the home network or the device.
	internet bool
	replies  bool // it has ports of its own: what answers a connection made to it goes out
	webPort  bool // the DLNA renderer on the device (letThrough), for one that plays media
	// What a declared network opens (netdeclared.go): the device itself, the home networks, and for one
	// that declares only the device, no name lookup even through a resolver on it.
	loopback, local, noLoopbackDNS bool
}

// homeNets are the addresses that are never "the internet": private, local, shared, multicast and
// reserved ones. The device's own networks come on top (netRules.lan), for a home numbered otherwise.
var homeNets = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"), netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("ff00::/8"),
}

// rules is the chain's rules for IPv4 or IPv6, in order, without the refusal that ends it.
func (r netRules) rules(v6 bool) [][]string {
	ofFamily := func(a netip.Addr) bool { return a.Is6() == v6 }
	var out [][]string
	if r.replies {
		out = append(out, []string{"-m", "state", "--state", "ESTABLISHED,RELATED", "-j", "RETURN"})
	}
	if r.webPort {
		out = append(out, []string{"-o", "lo", "-p", "tcp", "--dport", webPort, "-j", "RETURN"})
	}
	if r.noLoopbackDNS {
		for _, proto := range []string{"udp", "tcp"} {
			out = append(out, []string{"-o", "lo", "-p", proto, "--dport", "53", "-j", "REJECT"})
		}
	}
	for _, ns := range r.dns {
		if !ofFamily(ns) {
			continue
		}
		for _, proto := range []string{"udp", "tcp"} {
			out = append(out, []string{"-d", ns.String(), "-p", proto, "--dport", "53", "-j", "RETURN"})
		}
	}
	for _, a := range r.allow {
		if !ofFamily(a.addr) {
			continue
		}
		ports := strconv.Itoa(a.lo)
		if a.hi != a.lo {
			ports += ":" + strconv.Itoa(a.hi)
		}
		out = append(out, []string{"-d", a.addr.String(), "-p", a.proto, "--dport", ports, "-j", "RETURN"})
	}
	if r.loopback {
		out = append(out, []string{"-o", "lo", "-j", "RETURN"})
	}
	if r.local {
		for _, p := range r.kept(v6) {
			out = append(out, []string{"-d", p.String(), "-j", "RETURN"})
		}
	}
	return out
}

// kept is the networks an "internet" chain refuses before it lets the rest through.
func (r netRules) kept(v6 bool) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range slices.Concat(homeNets, r.lan) {
		if p.Addr().Is6() == v6 && !slices.Contains(out, p.Masked()) {
			out = append(out, p.Masked())
		}
	}
	return out
}

func refuseRule(proto string) []string {
	if proto == "tcp" {
		// Said at once rather than left to time out.
		return []string{"-p", "tcp", "-j", "REJECT", "--reject-with", "tcp-reset"}
	}
	return []string{"-j", "REJECT"}
}

func ownerJump(uid uint32, chain string) []string {
	return []string{"-m", "owner", "--uid-owner", strconv.FormatUint(uint64(uid), 10), "-j", chain}
}

// recentName is the list the refused addresses go into, where the kernel keeps one.
func recentName(tool string, uid uint32) string {
	if strings.HasPrefix(tool, "ip6") {
		return "rvb6ref" + strconv.FormatUint(uint64(uid), 10)
	}
	return "rvbref" + strconv.FormatUint(uint64(uid), 10)
}

// A command can fail for the moment: the tables' lock is held, a busy device runs out of time, or
// something else took a chain out. Such a command is tried fenceTries times, fenceRetry after the first
// and twice as long after each further one.
const fenceTries = 5

var fenceRetry = 100 * time.Millisecond // a variable, for tests

func retried(do func() error) (err error) {
	wait := fenceRetry
	for n := 1; ; n++ {
		if err = do(); err == nil || n >= fenceTries {
			return err
		}
		time.Sleep(wait)
		wait *= 2
	}
}

// toolLacks is whether a command failed because the tool, or the kernel's table behind it, is not there.
func toolLacks(err error) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "Table does not exist") || strings.Contains(s, "Address family not supported") ||
		strings.Contains(s, "Protocol not supported")
}

// matchLacks is whether a rule was refused for what it asks for. iptables says the same of a chain that
// is not there, so it counts only where the chain still takes a plain rule.
func matchLacks(err error) bool {
	s := err.Error()
	return toolLacks(err) || strings.Contains(s, "No chain/target/match by that name") ||
		strings.Contains(s, "Couldn't load match") || strings.Contains(s, "Invalid argument")
}

// filtersByUser is whether this kernel and image can hold a user's traffic at all: the tool is there,
// and it takes a rule that matches the owner of a packet. false without an error says that it cannot;
// an error says that this could not be found out, which is not the same.
func (f *firewall) filtersByUser(tool string) (holds bool, err error) {
	err = retried(func() error {
		holds, err = f.probeOwner(tool)
		return err
	})
	return holds, err
}

// probeOwner asks once. netProbe is one chain for every add-on, so the lock is held for all of it.
func (f *firewall) probeOwner(tool string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.run(tool, "-N", netProbe) // there already, should an earlier one have been cut short
	defer func() {
		_ = f.run(tool, "-F", netProbe)
		_ = f.run(tool, "-X", netProbe)
	}()
	_ = f.run(tool, "-F", netProbe)
	plain := []string{"-A", netProbe, "-j", "RETURN"}
	if err := f.run(tool, plain...); err != nil {
		if toolLacks(err) {
			return false, nil
		}
		return false, err
	}
	err := f.run(tool, "-A", netProbe, "-m", "owner", "--uid-owner", "0", "-j", "RETURN")
	if err == nil {
		return true, nil
	}
	if !matchLacks(err) {
		return false, err
	}
	if again := f.run(tool, plain...); again != nil {
		return false, errors.Join(err, again)
	}
	return false, nil
}

// fenceUser puts r in force for uid: the new chain is filled and jumped to before the old one goes, so
// the user is never without one. An error leaves what was there.
func (f *firewall) fenceUser(tool string, uid uint32, r netRules) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := strconv.FormatUint(uint64(uid), 10)
	chain, next := netChain+id, netChainNew+id
	f.dropChain(tool, uid, next)
	if err := f.run(tool, "-N", next); err != nil {
		return err
	}
	// A kernel without the REJECT target (the Echo 2's) refuses by dropping: the add-on waits for its
	// answer in vain where it would have been told at once. Asked of the new chain, which nothing jumps to.
	reject := f.run(tool, "-A", next, "-j", "REJECT") == nil
	_ = f.run(tool, "-F", next)
	add := func(rule ...string) error {
		if i := slices.Index(rule, "REJECT"); i >= 0 && !reject {
			rule = append(slices.Clone(rule[:i]), "DROP")
		}
		return f.run(tool, append([]string{"-A", next}, rule...)...)
	}
	v6 := strings.HasPrefix(tool, "ip6")
	fail := func(err error) error {
		f.dropChain(tool, uid, next)
		return err
	}
	for _, rule := range r.rules(v6) {
		if err := add(rule...); err != nil {
			return fail(err)
		}
	}
	// Which addresses were refused, for the log; a kernel without the match just says how many.
	note := func(rule ...string) {
		_ = add(append(rule, "-m", "recent", "--name", recentName(tool, uid), "--rdest", "--set")...)
	}
	if r.internet {
		if !r.local {
			for _, p := range r.kept(v6) {
				note("-d", p.String())
				if err := add("-d", p.String(), "-j", "REJECT"); err != nil {
					return fail(err)
				}
			}
		}
		// The device itself, by whichever of its addresses.
		if !r.loopback {
			note("-o", "lo")
			if err := add("-o", "lo", "-j", "REJECT"); err != nil {
				return fail(err)
			}
		}
		if err := add("-j", "RETURN"); err != nil {
			return fail(err)
		}
	} else {
		note()
		_ = add(refuseRule("tcp")...) // only the manners of the refusal: the one below holds without it
		if err := add(refuseRule("")...); err != nil {
			return fail(err)
		}
	}
	if err := f.run(tool, append([]string{"-I", "OUTPUT", "1"}, ownerJump(uid, next)...)...); err != nil {
		return fail(err)
	}
	f.dropChain(tool, uid, chain)
	return f.run(tool, "-E", next, chain)
}

// dropChain takes a user's chain out, jumps and all; with f.mu held.
func (f *firewall) dropChain(tool string, uid uint32, chain string) {
	del := append([]string{"-D", "OUTPUT"}, ownerJump(uid, chain)...)
	for range 4 { // every copy, should one have gone in twice
		if f.run(tool, del...) != nil {
			break
		}
	}
	_ = f.run(tool, "-F", chain)
	_ = f.run(tool, "-X", chain)
}

// unfenceUser takes an add-on's chain out.
func (f *firewall) unfenceUser(tool string, uid uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := strconv.FormatUint(uint64(uid), 10)
	f.dropChain(tool, uid, netChainNew+id)
	f.dropChain(tool, uid, netChain+id)
}

// fenceHolds is whether OUTPUT still sends uid through its chain.
func (f *firewall) fenceHolds(tool string, uid uint32) bool {
	chain := netChain + strconv.FormatUint(uint64(uid), 10)
	return f.run(tool, append([]string{"-C", "OUTPUT"}, ownerJump(uid, chain)...)...) == nil
}

// refusedPackets is how many packets uid's chain has refused since it was made. An error is no count,
// which is not the same as none.
func (f *firewall) refusedPackets(tool string, uid uint32) (uint64, error) {
	out, err := f.list(tool, "-L", netChain+strconv.FormatUint(uint64(uid), 10), "-v", "-n", "-x")
	if err != nil {
		return 0, err
	}
	return countRejected(out), nil
}

// countRejected sums the packet counters of the rules that refuse, by REJECT or DROP, in iptables
// -L -v -n -x output.
func countRejected(out string) uint64 {
	var n uint64
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[2] != "REJECT" && f[2] != "DROP" {
			continue
		}
		if v, err := strconv.ParseUint(f[0], 10, 64); err == nil {
			n += v
		}
	}
	return n
}

// recentDir is where the kernel shows its lists; a variable, for tests.
var recentDir = "/proc/net/xt_recent"

// refusedAddresses is the latest addresses uid was refused, where the kernel kept them.
func refusedAddresses(tool string, uid uint32) []string {
	b, err := os.ReadFile(recentDir + "/" + recentName(tool, uid))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		first, _, _ := strings.Cut(line, " ")
		if a, ok := strings.CutPrefix(first, "src="); ok { // "src" is the list's word, the address is the destination
			out = append(out, a)
		}
	}
	if len(out) > 8 {
		out = out[len(out)-8:]
	}
	return out
}

// unfenceAll takes out every chain of an add-on's that a daemon which went down left behind.
func (f *firewall) unfenceAll() {
	if f.disabled {
		return
	}
	for _, tool := range tools {
		out, err := f.list(tool, "-S")
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			chain, ok := strings.CutPrefix(strings.TrimSpace(line), "-N ")
			if !ok {
				continue
			}
			rest, ok := strings.CutPrefix(chain, netChain)
			if !ok {
				rest, ok = strings.CutPrefix(chain, netChainNew)
			}
			uid, err := strconv.ParseUint(rest, 10, 32)
			if !ok || err != nil || !IsAddonUID(uint32(uid)) {
				continue
			}
			f.mu.Lock()
			f.dropChain(tool, uint32(uid), chain)
			f.mu.Unlock()
		}
	}
}
