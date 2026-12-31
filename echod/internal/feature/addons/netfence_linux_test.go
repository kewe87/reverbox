//go:build linux && !panel

package addons

// The network rules against the real iptables and real connections: the test's own network namespace
// is the device, another one is the home network, the router and "the internet". Needs root, the
// image's iptables, python3, and a network namespace of its own so the machine's rules stay as they are:
//
//	sudo unshare --mount --net go test -run FenceOnTheWire ./internal/feature/addons

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

const wireServer = `
import selectors, socket, sys
sys.stdin.readline()
sel = selectors.DefaultSelector()
addrs = sys.argv[1].split(",")
for a in addrs:
    fam = socket.AF_INET6 if ":" in a else socket.AF_INET
    for port in (53, 80, 8123, 8555, 9000):
        s = socket.socket(fam, socket.SOCK_STREAM)
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind((a, port)); s.listen(64)
        sel.register(s, selectors.EVENT_READ, "tcp")
    for port in (53, 8555, 20050, 40000):
        s = socket.socket(fam, socket.SOCK_DGRAM)
        s.bind((a, port))
        sel.register(s, selectors.EVENT_READ, "udp")
print("ready", flush=True)
while True:
    for key, _ in sel.select():
        if key.data == "tcp":
            c, _ = key.fileobj.accept(); c.close()
        else:
            d, who = key.fileobj.recvfrom(100); key.fileobj.sendto(d, who)
`

const wireProbe = `
import socket, sys
for t in sys.argv[1:]:
    proto, addr, port = t.split("|")
    fam = socket.AF_INET6 if ":" in addr else socket.AF_INET
    s = socket.socket(fam, socket.SOCK_STREAM if proto == "tcp" else socket.SOCK_DGRAM)
    s.settimeout(1.5)
    try:
        s.connect((addr, int(port)))
        if proto == "udp":
            s.send(b"hello"); s.recv(100)
        got = "ok"
    except socket.timeout:
        got = "timeout"
    except OSError as e:
        got = "refused"
    s.close()
    print(t + "=" + got)
`

func command(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// wire builds the other side.
func wire(t *testing.T) {
	t.Helper()
	lan4 := []string{"192.168.77.1", "192.168.77.10", "192.168.77.30", "192.168.77.50"}
	lan6 := []string{"fd00:77::1", "fd00:77::10", "fd00:77::50"}
	public4, public6 := "203.0.113.10", "2001:db8:ffff::10"
	all := slices.Concat(lan4, lan6, []string{public4, public6})
	server := exec.Command("python3", "-u", "-c", wireServer, strings.Join(all, ","))
	server.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	stdin, err := server.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() }) // its namespace and the link go with it
	pid := strconv.Itoa(server.Process.Pid)
	command(t, "ip", "link", "set", "lo", "up")
	command(t, "ip", "link", "add", "rvbtest0", "type", "veth", "peer", "name", "rvbtest1")
	command(t, "ip", "link", "set", "rvbtest1", "netns", pid)
	there := func(args ...string) { command(t, append([]string{"nsenter", "-t", pid, "-n", "ip"}, args...)...) }
	there("link", "set", "lo", "up")
	there("link", "set", "rvbtest1", "up")
	for _, a := range lan4 {
		there("addr", "add", a+"/24", "dev", "rvbtest1")
	}
	for _, a := range lan6 {
		there("-6", "addr", "add", a+"/64", "dev", "rvbtest1", "nodad")
	}
	there("addr", "add", public4+"/32", "dev", "lo")
	there("-6", "addr", "add", public6+"/128", "dev", "lo", "nodad")
	command(t, "ip", "addr", "add", "192.168.77.5/24", "dev", "rvbtest0")
	command(t, "ip", "-6", "addr", "add", "fd00:77::5/64", "dev", "rvbtest0", "nodad")
	command(t, "ip", "link", "set", "rvbtest0", "up")
	command(t, "ip", "route", "add", "default", "via", "192.168.77.1")
	command(t, "ip", "-6", "route", "add", "default", "via", "fd00:77::1")
	if _, err := io.WriteString(stdin, "go\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the other side did not start: %q %v", line, err)
	}
}

// reach tries each target as uid and returns the ones that answered.
func reach(t *testing.T, uid uint32, targets []string) map[string]bool {
	t.Helper()
	cmd := exec.Command("python3", append([]string{"-c", wireProbe}, targets...)...)
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid, Groups: []uint32{aidInet}}}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the probe: %v", err)
	}
	ok := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if target, got, found := strings.Cut(line, "="); found {
			ok[target] = got == "ok"
		}
	}
	return ok
}

func TestFenceOnTheWire(t *testing.T) {
	ours, err1 := os.Readlink("/proc/self/ns/net")
	first, err2 := os.Readlink("/proc/1/ns/net")
	if os.Geteuid() != 0 || err1 != nil || err2 != nil || ours == first {
		t.Skip("needs root in a network namespace of its own")
	}
	for _, tool := range append(slices.Clone(tools), "python3", "nsenter", "ip") {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s here", tool)
		}
	}
	wire(t)
	dir := isolationWorld(t, nil)
	localNets = deviceNets // the namespace's own, as on a device
	if err := os.WriteFile(resolvFile, []byte("nameserver 192.168.77.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	local, err := net.Listen("tcp", "127.0.0.1:7000")
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	go func() {
		for {
			c, err := local.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	targets := []string{
		"tcp|192.168.77.10|8123", "udp|192.168.77.10|40000", "tcp|fd00:77::10|8123",
		"tcp|192.168.77.50|80", "tcp|fd00:77::50|80",
		"udp|192.168.77.1|53", "tcp|192.168.77.1|53", "tcp|192.168.77.1|80",
		"tcp|203.0.113.10|80", "udp|203.0.113.10|40000", "tcp|2001:db8:ffff::10|80",
		"tcp|127.0.0.1|7000",
	}
	// The control: with no rules of the add-on's, every one of them answers.
	for target, ok := range reach(t, 30005, targets) {
		if !ok {
			t.Fatalf("without rules %s does not answer, so its refusal would show nothing", target)
		}
	}
	expect := func(what string, uid uint32, allowed ...string) {
		t.Helper()
		got := reach(t, uid, targets)
		for _, target := range targets {
			if want := slices.Contains(allowed, target); got[target] != want {
				t.Errorf("%s: %s reached %t, want %t", what, target, got[target], want)
			}
		}
	}

	m := newManager(t.TempDir(), newFakeClock(), runTool)
	m.box = newBoxes()
	lf, err := openLog(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	man := netManifest("an-addon", nil, addonapi.CapNetDevice)
	i := m.isolationFor(record{ID: man.ID}, man, &cred{UID: 30005}, lf)
	if i == nil {
		t.Fatal("no hold on a declared network")
	}
	if err := i.begin(); err != nil {
		t.Fatal(err)
	}
	defer i.end()

	loopback := []string{"tcp|127.0.0.1|7000"}
	expect("net.device", 30005, loopback...)
	expect("another add-on's user", 30006, targets...)

	i.countRefused()
	if i.total == 0 {
		t.Error("no refusal was counted")
	}
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	t.Logf("its log: %s", strings.TrimSpace(string(log)))

	declare := func(d netDeclared) {
		t.Helper()
		i.prof = boxProfile{declared: &d}
		if err := i.refresh(); err != nil {
			t.Fatal(err)
		}
	}
	var home []string
	for _, target := range targets {
		if strings.Contains(target, "|192.168.77.") || strings.Contains(target, "|fd00:77::") {
			home = append(home, target)
		}
	}
	internet := []string{"tcp|203.0.113.10|80", "udp|203.0.113.10|40000", "tcp|2001:db8:ffff::10|80"}
	nameServer := []string{"udp|192.168.77.1|53", "tcp|192.168.77.1|53"}
	declare(netDeclared{local: true})
	expect("net.local", 30005, slices.Concat(home, loopback)...)
	declare(netDeclared{internet: true})
	expect("net.internet", 30005, slices.Concat(internet, nameServer)...)
	declare(netDeclared{internet: true, hosts: []catalog.NetHost{{Host: "203.0.113.10", Port: 80}}})
	expect("net.internet with a list", 30005, slices.Concat([]string{"tcp|203.0.113.10|80"}, nameServer)...)

	// With ports of its own the rule for replies has to load too.
	i.man.Ports = []catalog.Port{{Proto: "tcp", Port: 32500}}
	declare(netDeclared{local: true})

	// What was refused is in the access history, by the address and by the right it lacks.
	i.man.Ports = nil
	declare(netDeclared{device: true})
	i.countRefused() // the counters start again with the chain
	reach(t, 30005, []string{"tcp|192.168.77.50|80", "tcp|203.0.113.10|80"})
	i.countRefused()
	refused := map[string]string{}
	for _, a := range m.History(man.ID) {
		if a.Denied {
			refused[a.Target] = a.Right
		}
	}
	if refused["192.168.77.50"] != addonapi.CapNetLocal || refused["203.0.113.10"] != addonapi.CapNetInternet {
		t.Errorf("the refusals in the history: %v", refused)
	}

	// Gone with the add-on.
	i.end()
	for _, tool := range tools {
		if out := command(t, tool, "-w", "-S"); strings.Contains(out, "RVB") || strings.Contains(out, "30005") {
			t.Errorf("%s is left with:\n%s", tool, out)
		}
	}
	expect("removed", 30005, targets...)
}
