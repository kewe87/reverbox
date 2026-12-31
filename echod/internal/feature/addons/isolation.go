package addons

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Holding an add-on's network to what it declares (netdeclared.go): rules per user (netfence.go), put in
// before its program runs and kept while it runs. An add-on that declares nothing is not touched.
// docs/addon-api.md, "The network".

// The files the rules read; variables, for tests.
var (
	// offFile switches the restriction off for the add-ons it lists, one id a line, or "all": for
	// finding faults, over the device's own access (SSH, adb). It is in memory, so a reboot puts the
	// restriction back, and it counts only when root's own, which no add-on's user can make.
	offFile    = "/run/techo5-addon-sandbox.off"
	resolvFile = "/etc/resolv.conf"
	lookupHost = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	localNets = deviceNets
)

// How often a held add-on's rules are looked at, and sooner while an address it is to reach does not
// resolve, as at boot.
var (
	fenceEvery = 15 * time.Second
	fenceSoon  = 3 * time.Second
)

// boxProfile is what one add-on is held to.
type boxProfile struct {
	// declared is what its manifest says of its network, nil when it says nothing.
	declared *netDeclared
}

// boxes is the manager's hold on add-ons' networks. A manager without one (most tests) starts add-ons as
// they are.
type boxes struct {
	mu     sync.Mutex
	states map[string]boxState
}

func newBoxes() *boxes { return &boxes{states: map[string]boxState{}} }

// boxState is what the card says of one add-on's rules.
type boxState struct {
	Off     bool
	Problem string
	// Uncounted says the last count of what the rules refused failed: the access history may miss some.
	Uncounted bool
}

// state is add-on id's line, if it has one.
func (b *boxes) state(id string) (boxState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[id]
	return st, ok
}

// uncounted keeps whether the last count of add-on id's refusals failed.
func (b *boxes) uncounted(id string, failed bool) {
	st, ok := b.state(id)
	if ok && st.Uncounted != failed {
		st.Uncounted = failed
		b.set(id, &st)
	}
}

func (b *boxes) set(id string, st *boxState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st == nil {
		delete(b.states, id)
	} else {
		b.states[id] = *st
	}
}

// resetBoxes takes out the rules a daemon that went down left behind.
func (m *Manager) resetBoxes() {
	if m.box != nil {
		m.fw.unfenceAll()
	}
}

// forgetBox drops what is kept of an add-on that was removed.
func (m *Manager) forgetBox(id string) {
	if m.box != nil {
		m.box.set(id, nil)
	}
}

// isolation is one add-on's rules, for as long as its supervising loop runs.
type isolation struct {
	m    *Manager
	id   string
	uid  uint32
	prof boxProfile
	man  catalog.Manifest
	lf   *logFile

	cancel context.CancelFunc
	done   chan struct{}

	// What the watcher keeps; it is not running while begin and end touch these.
	byUser  map[string]bool         // by tool: whether this kernel holds a user's traffic
	applied map[string]string       // by tool: the rules in force
	refused map[string]uint64       // by tool: the counter as last read
	total   uint64                  // packets refused since it started
	found   map[string][]netip.Addr // by name: its latest addresses
	waiting bool                    // an address did not resolve
	problem string                  // why the last start could not hold its network
	remedy  string                  // what the card adds about a way out, or ""
	// recent is the listed internet hosts' addresses and when each was last seen (netdeclared.go).
	recent map[string]map[netip.Addr]time.Time
	// stamps is, by tool and refused address, the times the kernel has listed for it that were counted.
	stamps map[string]map[string]bool
	// stop ends the program, for rules that can no longer be held.
	stop atomic.Pointer[func()]
}

// unheld is a start that must not happen: the add-on's network cannot be held.
type unheld struct{ reason, remedy string }

func (e *unheld) Error() string { return e.reason }

// isolationFor is what holds one add-on's network while it runs, or nil: for one that declares nothing
// of it, for one that runs as root, whom no rule per user holds, on a Panel, whose add-ons are modules
// inside the daemon, and in tests.
func (m *Manager) isolationFor(rec record, man catalog.Manifest, c *cred, lf *logFile) *isolation {
	d := declaredNet(man)
	if m.box == nil || c == nil || wasmHost || d == nil {
		return nil
	}
	return &isolation{m: m, id: rec.ID, uid: c.UID, prof: boxProfile{declared: d}, man: man, lf: lf,
		found: map[string][]netip.Addr{}}
}

// switchedOff is whether the owner switched the restriction off for this add-on, for finding a fault.
func switchedOff(id string) bool {
	st, err := os.Lstat(offFile)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 {
		return false
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || sys.Uid != 0 && int(sys.Uid) != os.Geteuid() {
		return false
	}
	b, err := os.ReadFile(offFile)
	if err != nil {
		return false
	}
	for _, line := range strings.Fields(string(b)) {
		if line == id || line == "all" {
			return true
		}
	}
	return false
}

// start starts sp's program, with its rules in when it has them (i not nil).
func (i *isolation) start(sp spec) (process, error) {
	if i == nil {
		return start(sp)
	}
	if err := i.begin(); err != nil {
		i.failed(err)
		return nil, err
	}
	p, err := start(sp)
	if err != nil {
		i.end()
		return nil, err
	}
	stop := p.Stop
	i.stop.Store(&stop)
	return p, nil
}

// begin prepares one start: the rules go in before the program runs. An error is a start that must not
// happen.
func (i *isolation) begin() (err error) {
	i.problem, i.remedy = "", ""
	if switchedOff(i.id) {
		i.lf.Note("NETWORK RESTRICTION SWITCHED OFF by " + offFile + ": it runs without it until that file is gone")
		slog.Warn("addons: an add-on's network restriction is switched off on the device", "id", i.id, "file", offFile)
		i.m.box.set(i.id, &boxState{Off: true})
		return nil
	}
	i.m.box.set(i.id, &boxState{})
	i.byUser, i.applied, i.refused, i.total = map[string]bool{}, map[string]string{}, map[string]uint64{}, 0
	defer func() {
		if err != nil {
			i.unfence()
		}
	}()
	for _, tool := range tools {
		// Without IPv6 in the kernel there is nothing of it to hold.
		needed := !strings.HasPrefix(tool, "ip6") || ipv6There()
		holds, err := i.m.fw.filtersByUser(tool)
		if err != nil {
			// Not known is not the same as not there: it does not start on it, and is tried again.
			if needed {
				return &unheld{reason: "its network rules: whether " + tool + " can hold one user's traffic could not be checked: " + err.Error()}
			}
			continue
		}
		i.byUser[tool] = holds
		// What it declared is what its owner agreed to: where that cannot be held it does not start.
		if !holds && needed {
			return &unheld{reason: "its network cannot be restricted to what it declares on this device (" + tool + " cannot hold one user's traffic)",
				remedy: holdRemedy(config.Get().Screen.Language)}
		}
	}
	if err := i.refresh(); err != nil {
		return &unheld{reason: "its network rules: " + err.Error()}
	}
	ctx, cancel := context.WithCancel(context.Background())
	i.cancel, i.done = cancel, make(chan struct{})
	go i.watch(ctx, i.done)
	return nil
}

// failed records a start that could not be held, for the card.
func (i *isolation) failed(err error) {
	var u *unheld
	if !errors.As(err, &u) {
		return
	}
	i.problem, i.remedy = u.reason, u.remedy
	i.m.box.set(i.id, &boxState{Problem: u.reason + u.remedy})
}

// gaveUp is what the card says when the add-on is given up on: a network that could not be held is said
// as that, and it is never started without instead.
func (i *isolation) gaveUp(otherwise string) string {
	if i == nil || i.problem == "" {
		return otherwise
	}
	return "it could not be isolated (" + i.problem + "), so it is not started. It is never started without that; Start tries again" + i.remedy
}

// end follows the program's exit, with everything of its user gone already.
func (i *isolation) end() {
	if i == nil || i.cancel == nil {
		return
	}
	i.stop.Store(nil)
	i.cancel()
	<-i.done
	i.cancel = nil
	i.unfence()
	if i.problem == "" {
		i.m.box.set(i.id, nil)
	}
}

func (i *isolation) unfence() {
	for tool, ok := range i.byUser {
		if ok {
			i.m.fw.unfenceUser(tool, i.uid)
		}
	}
	i.applied = map[string]string{}
}

func (i *isolation) watch(ctx context.Context, done chan struct{}) {
	defer close(done)
	for {
		wait := fenceEvery
		if i.waiting {
			wait = fenceSoon
		}
		select {
		case <-ctx.Done():
			i.countRefused()
			return
		case <-time.After(wait):
		}
		i.countRefused()
		if err := i.refresh(); err != nil {
			slog.Warn("addons: a held add-on's rules could not be renewed; the ones in force stay", "id", i.id, "err", err)
			i.stopUnheld()
		}
	}
}

// stopUnheld ends a program whose declared network is no longer held: its chain was taken out and could
// not be put back. It is then started again only if the rules can be.
func (i *isolation) stopUnheld() {
	for tool, ok := range i.byUser {
		if !ok || i.m.fw.fenceHolds(tool, i.uid) {
			continue
		}
		if stop := i.stop.Swap(nil); stop != nil {
			i.lf.Note("stopped: its network rules were taken out and could not be put back")
			slog.Error("addons: an add-on's network rules could not be held; it is stopped", "id", i.id, "tool", tool)
			(*stop)()
		}
		return
	}
}

// countRefused says how many more packets the rules have refused, and to which addresses.
func (i *isolation) countRefused() {
	var more uint64
	var to []string
	uncounted := false
	for tool := range i.applied {
		n, err := i.m.fw.refusedPackets(tool, i.uid)
		if err != nil {
			uncounted = true
			continue
		}
		if last := i.refused[tool]; n > last {
			more += n - last
			to = append(to, refusedAddresses(tool, i.uid)...)
			i.noteRefused(tool, n-last)
		}
		i.refused[tool] = n
	}
	if len(i.applied) > 0 {
		i.m.box.uncounted(i.id, uncounted)
	}
	if more == 0 {
		return
	}
	i.total += more
	said := fmt.Sprintf("its network rules refused %d more packets (%d since it started)", more, i.total)
	if len(to) > 0 {
		said += ", lately to " + strings.Join(to, ", ")
	}
	i.lf.Note(said)
	slog.Info("addons: connections of a held add-on refused", "id", i.id, "packets", more, "total", i.total, "to", to)
}

// refresh resolves where the add-on may connect to and puts the rules in force where they changed or
// were taken out.
func (i *isolation) refresh() error {
	rules := i.rules()
	var errs []error
	for _, tool := range tools {
		if !i.byUser[tool] {
			continue
		}
		sig := fmt.Sprint(rules.rules(strings.HasPrefix(tool, "ip6")), rules.internet, rules.kept(strings.HasPrefix(tool, "ip6")))
		if i.applied[tool] == sig && i.m.fw.fenceHolds(tool, i.uid) {
			continue
		}
		if err := retried(func() error { return i.m.fw.fenceUser(tool, i.uid, rules) }); err != nil {
			errs = append(errs, err)
			continue
		}
		i.applied[tool], i.refused[tool] = sig, 0
	}
	return errors.Join(errs...)
}

// resolve is host's addresses, the last known ones while it does not answer.
func (i *isolation) resolve(host string) []netip.Addr {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap().WithZone("")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, err := lookupHost(ctx, host)
	if err != nil || len(got) == 0 {
		i.waiting = true
		return i.found[host]
	}
	for n := range got {
		got[n] = got[n].Unmap().WithZone("")
	}
	slices.SortFunc(got, netip.Addr.Compare)
	i.found[host] = slices.Compact(got)
	return i.found[host]
}

// rules is what the add-on may reach now.
func (i *isolation) rules() netRules {
	i.waiting = false
	// Answering what connects to its ports sends data to whoever that is: a declaration without the home
	// network has no ports (catalog), and is given no replies either.
	r := netRules{replies: len(i.man.Ports) > 0 && i.prof.declared.local,
		webPort: slices.Contains(i.man.Capabilities, addonapi.CapMedia) && rendererToo(i.man)}
	i.declaredRules(&r, i.prof.declared)
	return r
}

// nameServers are the resolvers the device asks.
func nameServers() []netip.Addr {
	b, err := os.ReadFile(resolvFile)
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "nameserver" {
			if a, err := netip.ParseAddr(f[1]); err == nil {
				out = append(out, a.Unmap().WithZone(""))
			}
		}
	}
	return out
}

// deviceNets are the networks the device's interfaces are on.
func deviceNets() []netip.Prefix {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && !p.Addr().IsLoopback() && p.Bits() > 0 {
			out = append(out, p.Masked())
		}
	}
	return out
}
