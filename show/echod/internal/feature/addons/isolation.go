package addons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Isolating an add-on: every add-on that does not run as root is started in a box (lib/sandbox), and
// one that asks for it, or is pinned here, in a narrow one with a file system of its own and a network
// held to what it is for. docs/addon-api.md, "Isolation".

// pinned is what the firmware holds an add-on to whatever its addon.json says: a browser shows pages
// from elsewhere, and releases made before "sandbox" say nothing.
var pinned = map[string]catalog.Sandbox{
	"reverbox-view": {
		Level:     catalog.SandboxStrict,
		Network:   catalog.NetworkHomeAssistant,
		HostsFrom: []string{"address", "ha_address"},
		PeersFrom: []string{"camera_hosts"},
	},
	// A browser too, on the internet only: never the home network.
	"reverbox-youtube": {Level: catalog.SandboxStrict, Network: catalog.NetworkInternet},
}

// otherSitesSetting is the browser's setting that lets its page lead elsewhere: with it on, the
// internet is open to it too, and the home network stays shut.
const otherSitesSetting = "allow_other_sites"

// boxProfile is what one add-on is held to.
type boxProfile struct {
	strict  bool
	network string
	// hostsFrom and peersFrom name its settings that list addresses.
	hostsFrom, peersFrom []string
	// declared is what its manifest says of its network, which narrows the rest (netdeclared.go).
	declared *netDeclared
}

// profileFor is the narrower of what the add-on says and what is pinned for it.
func profileFor(id string, said *catalog.Sandbox) boxProfile {
	var p boxProfile
	apply := func(s catalog.Sandbox) {
		p.strict = p.strict || s.Level == catalog.SandboxStrict
		switch {
		case s.Network == catalog.NetworkOpen || p.network == catalog.NetworkNone:
		case p.network == catalog.NetworkOpen || s.Network == catalog.NetworkNone:
			p.network, p.hostsFrom, p.peersFrom = s.Network, s.HostsFrom, s.PeersFrom
		}
	}
	if pin, ok := pinned[id]; ok {
		apply(pin)
	}
	if said != nil {
		apply(*said)
	}
	return p
}

func (p boxProfile) level() string {
	if p.strict {
		return catalog.SandboxStrict
	}
	return catalog.SandboxCompatible
}

// HomeAddresser is an API that knows where Home Assistant is, as "http://host:port", "" when it does
// not.
type HomeAddresser interface{ HomeAddress() string }

// The files the isolation reads and writes; variables, for tests.
var (
	// offFile switches the isolation off for the add-ons it lists, one id a line, or "all": for
	// finding faults, over the device's own access (SSH, adb). It is in memory, so a reboot puts the
	// isolation back, and it counts only when root's own, which no add-on's user can make.
	offFile    = "/run/techo5-addon-sandbox.off"
	resolvFile = "/etc/resolv.conf"
	hostsPath  = "/etc/hosts"
	etcDir     = "/etc"
	// libraryViews is libraries.DefaultViewsDir.
	libraryViews = "/data/techo5-libraries/views"
	lookupHost   = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	localNets = deviceNets
)

// boxStateFile, in RunDir, is what the security self-check reads (lib/seccheck).
const boxStateFile = ".sandbox.json"

// How often an isolated add-on's rules and name files are looked at, and sooner while an address it
// is to reach does not resolve, as at boot.
var (
	fenceEvery = 15 * time.Second
	fenceSoon  = 3 * time.Second
)

// webRTCPort is where Home Assistant's go2rtc takes a viewer's connection, and iceFrom the lowest of
// the ports the other end of a live picture picks for itself.
const (
	webRTCPort = 8555
	iceFrom    = 1024
)

// boxes is the manager's isolation. A manager without one (most tests) starts add-ons as they are.
type boxes struct {
	mu      sync.Mutex
	running map[string]*isolation
	states  map[string]boxState
}

func newBoxes() *boxes {
	return &boxes{running: map[string]*isolation{}, states: map[string]boxState{}}
}

// boxState is one add-on's line of the security self-check.
type boxState struct {
	Level   string   `json:"level"`
	Network string   `json:"network,omitempty"`
	Missing []string `json:"missing,omitempty"`
	Off     bool     `json:"off,omitempty"`
	Problem string   `json:"problem,omitempty"`
	// Uncounted says the last count of what the rules refused failed: the access history may miss some.
	Uncounted bool `json:"uncounted,omitempty"`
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
	j, err := json.Marshal(map[string]any{"addons": b.states})
	if err != nil {
		return
	}
	if err := os.MkdirAll(RunDir, 0o755); err != nil {
		return
	}
	if err := writeWhole(filepath.Join(RunDir, boxStateFile), j, 0o644); err != nil {
		slog.Warn("addons: recording the isolation for the security check", "err", err)
	}
}

// resetBoxes takes out what a daemon that went down left: its rules and its record.
func (m *Manager) resetBoxes() {
	if m.box == nil {
		return
	}
	m.fw.unfenceAll()
	_ = os.Remove(filepath.Join(RunDir, boxStateFile))
}

// SettingsChanged is an add-on's settings saved: where it may connect to may have changed with them.
func (m *Manager) SettingsChanged(id string) {
	if m.box == nil {
		return
	}
	m.box.mu.Lock()
	i := m.box.running[id]
	m.box.mu.Unlock()
	if i != nil {
		select {
		case i.poke <- struct{}{}:
		default:
		}
	}
}

// forgetBox drops what the security check is told of an add-on that was removed.
func (m *Manager) forgetBox(id string) {
	if m.box != nil {
		m.box.set(id, nil)
	}
}

// isolation is one add-on's box and rules, for as long as its supervising loop runs.
type isolation struct {
	m    *Manager
	id   string
	uid  uint32
	prof boxProfile
	man  catalog.Manifest
	// dir is its folder, bin its program's and state its own.
	dir, bin, state string
	lf              *logFile
	cred            *cred
	sealed          string // the folder its program unpacks into and then only reads, or "" (sealed.go)

	poke   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}

	// What the watcher keeps; it is not running while start and end touch these.
	byUser  map[string]bool         // by tool: whether this kernel holds a user's traffic
	applied map[string]string       // by tool: the rules in force
	refused map[string]uint64       // by tool: the counter as last read
	total   uint64                  // packets refused since it started
	found   map[string][]netip.Addr // by name: its latest addresses
	waiting bool                    // an address did not resolve
	missing []string
	problem string // why the last start could not isolate it
	// recent is the listed internet hosts' addresses and when each was last seen (netdeclared.go).
	recent map[string]map[netip.Addr]time.Time
	// stamps is, by tool and refused address, the times the kernel has listed for it that were counted.
	stamps map[string]map[string]bool
	// stop ends the program in this box, for rules that can no longer be held.
	stop atomic.Pointer[func()]
}

func (m *Manager) apiNow() API {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.api
}

// isolationFor is what keeps one add-on apart while it runs, or nil: for one that runs as root, whom
// no box holds, on a Panel, whose add-ons are modules inside the daemon, and in tests.
func (m *Manager) isolationFor(rec record, man catalog.Manifest, a *addon, c *cred, lf *logFile) *isolation {
	if m.box == nil || c == nil || wasmHost {
		return nil
	}
	prof := profileFor(rec.ID, man.Sandbox)
	prof.declared = declaredNet(man)
	return &isolation{m: m, id: rec.ID, uid: c.UID, cred: c, prof: prof, man: man,
		dir: a.dir, bin: a.binDir(), state: filepath.Join(a.dir, "state"), lf: lf,
		sealed: sealedFolder(a.dir, rec.ID, rec.Version, prof),
		poke:   make(chan struct{}, 1), found: map[string][]netip.Addr{}}
}

// switchedOff is whether the owner switched the isolation off for this add-on, for finding a fault.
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

// start starts sp's program, in its box when it has one (i not nil). ctx ends an unpacking that has
// to come first (sealed.go).
func (i *isolation) start(ctx context.Context, sp *spec) (process, error) {
	if i == nil {
		return start(*sp)
	}
	if err := i.begin(sp); err != nil {
		return nil, err
	}
	run := *sp
	var err error
	if run.Box != nil && i.sealed != "" {
		run.Env = append(slices.Clone(run.Env), addonapi.EnvSealed+"="+i.sealed)
		err = i.prepare(ctx, run)
	}
	var p process
	if err == nil {
		p, err = start(run)
	}
	if err != nil {
		i.failed(err)
		i.end()
		return nil, err
	}
	stop := p.Stop
	i.stop.Store(&stop)
	return p, nil
}

// begin prepares one start: the rules go in before the program runs, and sp is given its box. An
// error is a start that must not happen.
func (i *isolation) begin(sp *spec) (err error) {
	if i == nil {
		return nil
	}
	sp.Box, sp.Boxed = nil, nil // nothing of the start before this one
	i.missing, i.problem = nil, ""
	off := switchedOff(i.id)
	// A sealed folder nobody has sealed for is not to be trusted later: without the box, or for a
	// version from before, it goes, and is unpacked anew when it is needed again.
	if _, ok := sealedSince[i.id]; ok && (off || i.sealed == "") {
		if err := os.RemoveAll(filepath.Join(i.dir, sealedName)); err != nil {
			slog.Warn("addons: removing an add-on's sealed program folder", "id", i.id, "err", err)
		}
	}
	if off {
		i.lf.Note("ISOLATION SWITCHED OFF by " + offFile + ": it runs without its box until that file is gone")
		slog.Warn("addons: an add-on's isolation is switched off on the device", "id", i.id, "file", offFile)
		i.m.box.set(i.id, &boxState{Level: i.prof.level(), Network: i.prof.networkName(), Off: true})
		return nil
	}
	defer func() {
		if err != nil {
			i.failed(err)
			i.unfence()
		}
	}()
	cfg := &sandbox.Config{Strict: i.prof.strict}
	if i.prof.held() {
		cfg.NoNetwork = i.prof.network == catalog.NetworkNone
		i.byUser, i.applied, i.refused, i.total = map[string]bool{}, map[string]string{}, map[string]uint64{}, 0
		for _, tool := range tools {
			v6 := strings.HasPrefix(tool, "ip6")
			holds, err := i.m.fw.filtersByUser(tool)
			if err != nil {
				// Not known is not the same as not there: nothing is opened on it, and the start is
				// tried again. Only where nothing would be open does it go on.
				if !cfg.NoNetwork && (!v6 || ipv6There()) {
					return &sandbox.SetupError{Reason: "its network rules: whether " + tool + " can hold one user's traffic could not be checked: " + err.Error()}
				}
				cfg.NoIPv6 = cfg.NoIPv6 || v6
				continue
			}
			i.byUser[tool] = holds
			if holds {
				continue
			}
			// What it declared is what its owner agreed to: where that cannot be held it does not start.
			if i.prof.declared != nil && !cfg.NoNetwork && (!v6 || ipv6There()) {
				return &sandbox.SetupError{Reason: "its network cannot be restricted to what it declares on this device (" + tool + " cannot hold one user's traffic)"}
			}
			if v6 {
				// What cannot be held is not opened.
				cfg.NoIPv6 = true
				i.missing = append(i.missing, "IPv6 rules by user (IPv6 is shut for it)")
			} else if !cfg.NoNetwork {
				i.missing = append(i.missing, "network rules by user (its network is NOT restricted)")
			}
		}
	}
	if err := i.prepareFiles(cfg); err != nil {
		return &sandbox.SetupError{Reason: err.Error()}
	}
	if err := i.refresh(); err != nil {
		return &sandbox.SetupError{Reason: "its network rules: " + err.Error()}
	}
	sp.Box, sp.Boxed = cfg, i.boxed

	ctx, cancel := context.WithCancel(context.Background())
	i.cancel, i.done = cancel, make(chan struct{})
	go i.watch(ctx, i.done)
	i.m.box.mu.Lock()
	i.m.box.running[i.id] = i
	i.m.box.mu.Unlock()
	return nil
}

// boxed is what the box had to leave out, once the program is running in it.
func (i *isolation) boxed(r sandbox.Report) {
	missing := slices.Concat(i.missing, r.Missing)
	if len(missing) > 0 {
		s := strings.Join(missing, ", ")
		i.lf.Note("isolated, but this kernel lacks: " + s)
		slog.Warn("addons: an add-on's isolation is incomplete on this kernel", "id", i.id, "missing", s)
	}
	i.m.box.set(i.id, &boxState{Level: i.prof.level(), Network: i.prof.networkName(), Missing: missing})
}

// failed records a start that could not be isolated, for the card and the security check.
func (i *isolation) failed(err error) {
	if i == nil {
		return
	}
	var setup *sandbox.SetupError
	if !errors.As(err, &setup) {
		return
	}
	i.problem = setup.Reason
	i.m.box.set(i.id, &boxState{Level: i.prof.level(), Network: i.prof.networkName(), Problem: setup.Reason})
}

// gaveUp is what the card says when the add-on is given up on: a box that could not be built is said
// as that, and it is never started without one instead.
func (i *isolation) gaveUp(otherwise string) string {
	if i == nil || i.problem == "" {
		return otherwise
	}
	return "it could not be isolated (" + i.problem + "), so it is not started. It is never started without that; Start tries again"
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
	i.m.box.mu.Lock()
	delete(i.m.box.running, i.id)
	i.m.box.mu.Unlock()
	i.unfence()
	_ = os.RemoveAll(filepath.Join(RunDir, i.id, "etc"))
	_ = os.Remove(filepath.Join(RunDir, i.id)) // when nothing else is in it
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
	if !i.prof.strict && !i.prof.held() {
		<-ctx.Done() // no rules to hold and no name files to keep: nothing to wake for
		return
	}
	for {
		wait := fenceEvery
		if i.waiting {
			wait = fenceSoon
		}
		select {
		case <-ctx.Done():
			i.countRefused()
			return
		case <-i.poke:
		case <-time.After(wait):
		}
		i.countRefused()
		if err := i.refresh(); err != nil {
			slog.Warn("addons: an isolated add-on's rules could not be renewed; the ones in force stay", "id", i.id, "err", err)
			i.stopUnheld()
		}
	}
}

// stopUnheld ends a program whose declared network is no longer held: its chain was taken out and could
// not be put back. It is then started again only if the rules can be.
func (i *isolation) stopUnheld() {
	if i.prof.declared == nil {
		return
	}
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
	slog.Info("addons: connections of an isolated add-on refused", "id", i.id, "packets", more, "total", i.total, "to", to)
}

// userFiles is who the add-on is, as a program in a strict box can look it up.
func (i *isolation) userFiles() map[string][]byte {
	return map[string][]byte{
		"/etc/passwd": []byte(fmt.Sprintf("root:x:0:0::/nonexistent:/bin/false\naddon:x:%d:%d::%s:/bin/false\n", i.uid, i.uid, i.state)),
		"/etc/group":  []byte(fmt.Sprintf("root:x:0:\naddon:x:%d:\ninet:x:%d:addon\n", i.uid, aidInet)),
	}
}

// prepareFiles builds the file system of a strict box.
func (i *isolation) prepareFiles(cfg *sandbox.Config) error {
	if !i.prof.strict {
		return nil
	}
	run := filepath.Join(RunDir, i.id)
	at := filepath.Join(RunDir, ".sandbox-root")
	for dir, mode := range map[string]os.FileMode{at: 0o700, run: 0o711, filepath.Join(run, "etc"): 0o755} {
		if err := os.MkdirAll(dir, mode); err != nil {
			return err
		}
		if !isRealDir(dir) {
			return fmt.Errorf("%s is not a directory", dir)
		}
		if err := os.Chmod(dir, mode); err != nil {
			return err
		}
	}
	if err := os.Chmod(RunDir, 0o755); err != nil {
		return err
	}
	root := &sandbox.Root{
		At: at,
		Binds: []sandbox.Bind{
			{Path: i.bin, Exec: true},
			{Path: i.state, Write: true, Exec: true},
			// Its sockets and, as a mount of its own inside, its scratch memory.
			{Path: run, Recursive: true},
		},
		DRM:   slices.Contains(i.man.Capabilities, addonapi.CapPanel),
		TmpMB: 16, ShmMB: 16,
		Files: i.userFiles(),
		// Kept beside its sockets by refresh: the device's own files are replaced when the network
		// changes, which a bind of one would not follow.
		Links: map[string]string{
			"/etc/resolv.conf": filepath.Join(run, "etc", "resolv.conf"),
			"/etc/hosts":       filepath.Join(run, "etc", "hosts"),
		},
	}
	// Its sealed program folder, read-only here (sealed.go): only its user's unpacking run writes it.
	if i.sealed != "" {
		if err := os.MkdirAll(i.sealed, 0o700); err != nil {
			return err
		}
		if !isRealDir(i.sealed) {
			return fmt.Errorf("%s is not a directory", i.sealed)
		}
		chown(i.sealed, i.cred)
		root.Binds = append(root.Binds, sandbox.Bind{Path: i.sealed, Exec: true})
	}
	if slices.Contains(i.man.Capabilities, addonapi.CapSoundUpload) {
		root.Binds = append(root.Binds, sandbox.Bind{Path: filepath.Join(i.dir, UploadsName), Optional: true})
	}
	// A file of the owner's libraries kept on the device is opened by its path (library.open), under a
	// folder for each add-on that only its own user can enter; the folders come and go with what is opened.
	if slices.Contains(i.man.Capabilities, addonapi.CapLibraryRead) {
		if err := os.MkdirAll(libraryViews, 0o711); err != nil {
			slog.Warn("addons: an isolated add-on will not see the files kept for it", "id", i.id, "err", err)
		}
		root.Binds = append(root.Binds, sandbox.Bind{Path: libraryViews, Optional: true})
	}
	// The time zone: the name is read from where the link leads.
	localtime := filepath.Join(etcDir, "localtime")
	if target, err := os.Readlink(localtime); err == nil {
		root.Links["/etc/localtime"] = target
	} else if b, err := os.ReadFile(localtime); err == nil {
		root.Files["/etc/localtime"] = b
	}
	if b, err := os.ReadFile(filepath.Join(etcDir, "timezone")); err == nil {
		root.Files["/etc/timezone"] = b
	}
	cfg.Root = root
	return nil
}

// refresh resolves where the add-on may connect to, puts the rules in force where they changed or
// were taken out, and keeps a strict box's name files.
func (i *isolation) refresh() error {
	rules, names := i.rules()
	if i.prof.strict {
		if err := i.writeNames(names); err != nil {
			return err
		}
	}
	if !i.prof.held() {
		return nil
	}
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

// writeNames keeps the box's resolv.conf and hosts: the device's own, with the addresses the rules
// were made for first, so the add-on connects to those and not to others a name answers.
func (i *isolation) writeNames(names map[string][]netip.Addr) error {
	dir := filepath.Join(RunDir, i.id, "etc")
	resolv, _ := os.ReadFile(resolvFile)
	var hosts strings.Builder
	pinnedNames := map[string]bool{}
	keys := make([]string, 0, len(names))
	for name := range names {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	for _, name := range keys {
		for _, a := range names[name] {
			fmt.Fprintf(&hosts, "%s\t%s\n", a, name)
			pinnedNames[name] = true
		}
	}
	own, _ := os.ReadFile(hostsPath)
	for _, line := range strings.Split(string(own), "\n") {
		if f := strings.Fields(line); len(f) < 2 || !slices.ContainsFunc(f[1:], func(n string) bool { return pinnedNames[n] }) {
			if line != "" {
				hosts.WriteString(line + "\n")
			}
		}
	}
	for name, content := range map[string][]byte{"resolv.conf": resolv, "hosts": []byte(hosts.String())} {
		p := filepath.Join(dir, name)
		if old, err := os.ReadFile(p); err == nil && string(old) == string(content) {
			continue
		}
		if err := writeWhole(p, content, 0o644); err != nil {
			return err
		}
		if err := os.Chmod(p, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// settings is the add-on's saved settings (feature/addonhost keeps them beside it, root's).
func (i *isolation) settings() map[string]any {
	out := map[string]any{}
	b, err := os.ReadFile(filepath.Join(i.dir, "settings.json"))
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// target is an address as the owner wrote it: a machine and, when given, a port.
type target struct {
	host   string
	lo, hi int // 0 when none is given
	proto  string
}

// parsePage reads an address as the browser does: http is assumed, and the port is the scheme's.
func parsePage(s string) (target, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return target{}, false
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return target{}, false
	}
	port := 80
	switch strings.ToLower(u.Scheme) {
	case "https", "wss":
		port = 443
	case "http", "ws":
	default:
		return target{}, false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return target{}, false
		}
		port = n
	}
	return target{host: strings.ToLower(u.Hostname()), lo: port, hi: port, proto: "tcp"}, true
}

// parsePeer reads one further machine a live picture comes from: host, host:port or host:from-to,
// with /tcp or /udp. One machine, never a whole network.
func parsePeer(s string) (target, error) {
	t := target{}
	rest, proto, slashed := strings.Cut(strings.TrimSpace(s), "/")
	if slashed {
		if proto != "tcp" && proto != "udp" {
			return t, fmt.Errorf("%q: after the slash comes tcp or udp (one machine, not a network)", s)
		}
		t.proto = proto
	}
	host, ports := rest, ""
	if h, p, err := net.SplitHostPort(rest); err == nil {
		host, ports = h, p
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" || strings.ContainsAny(host, " *?") {
		return t, fmt.Errorf("%q: no machine", s)
	}
	t.host = host
	if ports != "" {
		from, to, ranged := strings.Cut(ports, "-")
		lo, err := strconv.Atoi(from)
		hi := lo
		if err == nil && ranged {
			hi, err = strconv.Atoi(to)
		}
		if err != nil || lo < 1 || hi < lo || hi > 65535 {
			return t, fmt.Errorf("%q: not a port", s)
		}
		t.lo, t.hi = lo, hi
	}
	return t, nil
}

// wordList is a setting that lists several things, with commas, semicolons or spaces between them.
func wordList(v any) []string {
	s, _ := v.(string)
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' || r == '\r' })
}

// peers are the further machines: from the settings that list them, and from net.allow in the
// add-on's folder, which is root's and written over the device's own access.
func (i *isolation) peers(values map[string]any) []target {
	var said []string
	for _, k := range i.prof.peersFrom {
		said = append(said, wordList(values[k])...)
	}
	if b, err := os.ReadFile(filepath.Join(i.dir, "net.allow")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line, _, _ = strings.Cut(line, "#")
			said = append(said, strings.Fields(line)...)
		}
	}
	var out []target
	for _, s := range said {
		t, err := parsePeer(s)
		if err != nil {
			slog.Warn("addons: an exception to an add-on's network rules does not read", "id", i.id, "err", err)
			continue
		}
		out = append(out, t)
	}
	return out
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

// rules is what the add-on may reach now, and the names it was worked out from.
func (i *isolation) rules() (r netRules, names map[string][]netip.Addr) {
	i.waiting = false
	// Answering what connects to its ports sends data to whoever that is: a declaration without the home
	// network has no ports (catalog), and is given no replies either.
	r = netRules{replies: len(i.man.Ports) > 0 && (i.prof.declared == nil || i.prof.declared.local),
		webPort: slices.Contains(i.man.Capabilities, addonapi.CapMedia) && rendererToo(i.man)}
	names = map[string][]netip.Addr{}
	if i.prof.network == catalog.NetworkNone {
		return netRules{}, names
	}
	d := i.prof.declared
	if i.prof.network == catalog.NetworkOpen {
		if d != nil {
			i.declaredRules(&r, d, names)
		}
		return r, names
	}
	if d != nil {
		defer func() { i.narrow(&r, d, names) }()
	}
	r.dns = nameServers()
	values := i.settings()
	other, _ := values[otherSitesSetting].(bool)
	r.internet = i.prof.network == catalog.NetworkInternet || other
	if r.internet {
		r.lan = localNets()
	}
	if i.prof.network != catalog.NetworkHomeAssistant {
		return r, names
	}
	allow := func(t target, proto string, lo, hi int) {
		for _, a := range i.resolve(t.host) {
			if a.IsUnspecified() || a.IsMulticast() {
				continue
			}
			x := netAllow{addr: a, proto: proto, lo: lo, hi: hi}
			if !slices.Contains(r.allow, x) {
				r.allow = append(r.allow, x)
			}
			if _, err := netip.ParseAddr(t.host); err != nil {
				names[t.host] = i.found[t.host]
			}
		}
	}
	var pages []target
	var haPages []target // the ones that are Home Assistant's: its live pictures come from it
	if h, ok := i.m.apiNow().(HomeAddresser); ok {
		if t, ok := parsePage(h.HomeAddress()); ok {
			haPages = append(haPages, t)
		}
	}
	for _, k := range i.prof.hostsFrom {
		s, _ := values[k].(string)
		if t, ok := parsePage(s); ok {
			pages = append(pages, t)
			if strings.HasPrefix(k, "ha_") {
				haPages = append(haPages, t)
			}
		}
	}
	// With no other word of where Home Assistant is, the page shown is taken for it.
	if len(haPages) == 0 && len(pages) > 0 {
		haPages = pages[:1]
	}
	for _, t := range slices.Concat(haPages, pages) {
		allow(t, "tcp", t.lo, t.hi)
	}
	// A camera's live picture over WebRTC: Home Assistant answers on go2rtc's port or on ports of
	// its own picking. To Home Assistant's machine alone.
	for _, t := range haPages {
		allow(t, "tcp", webRTCPort, webRTCPort)
		allow(t, "udp", iceFrom, 65535)
	}
	for _, t := range i.peers(values) {
		switch {
		case t.lo == 0 && t.proto == "":
			allow(t, "tcp", webRTCPort, webRTCPort)
			allow(t, "udp", iceFrom, 65535)
		case t.lo == 0:
			allow(t, t.proto, iceFrom, 65535)
		case t.proto == "":
			allow(t, "tcp", t.lo, t.hi)
			allow(t, "udp", t.lo, t.hi)
		default:
			allow(t, t.proto, t.lo, t.hi)
		}
	}
	return r, names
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
