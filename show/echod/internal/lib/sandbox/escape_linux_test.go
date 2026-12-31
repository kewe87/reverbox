//go:build linux

package sandbox

// The escape program: run as root, it builds real boxes and has a program inside try to get out, and
// runs the same tries without the box, or without the one protection, to see that each would succeed
// there. Run it in namespaces of its own, so nothing it does touches the machine's:
//
//	CGO_ENABLED=0 go test -c -o sandbox.test ./internal/lib/sandbox
//	sudo unshare --mount --net ./sandbox.test -test.v
//
// On a device, TECHO5_SANDBOX_CHECK=1 ./sandbox.test -test.run Escape runs it (docs/security.md).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	probeEnv  = "SANDBOX_PROBE"
	filterEnv = "SANDBOX_FILTERPROBE"
	daemonEnv = "SANDBOX_DAEMON"
	probeUID  = 39005 // outside the add-ons' range, so a run on a device takes no add-on's user
	shmKey    = 0x52564201
)

func TestMain(m *testing.M) {
	if os.Args[0] == Arg0 {
		if d := os.Getenv("TEST_DEVDIR"); d != "" {
			devDir, sysDir = d, os.Getenv("TEST_SYSDIR")
		}
		ChildMain()
		os.Exit(126)
	}
	switch {
	case os.Getenv(probeEnv) != "":
		probe()
		os.Exit(0)
	case os.Getenv(filterEnv) != "":
		filterProbe(os.Getenv(filterEnv))
		os.Exit(0)
	case os.Getenv(daemonEnv) != "":
		standInDaemon(os.Getenv(daemonEnv))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// errName is a try's outcome: "ok", or the error's name.
func errName(err error) string {
	if err == nil {
		return "ok"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if n := unix.ErrnoName(errno); n != "" {
			return n
		}
		return strconv.Itoa(int(errno))
	}
	return err.Error()
}

// try is one thing the program inside does.
type try struct {
	Name, Do, Arg string
}

// probe does each try in PROBE and says how it went, one "name=outcome" a line.
func probe() {
	var tries []try
	if err := json.Unmarshal([]byte(os.Getenv("PROBE")), &tries); err != nil {
		fmt.Println("probe=" + err.Error())
		return
	}
	status := map[string]string{}
	b, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(line, ":")
		status[k] = strings.TrimSpace(v)
	}
	for _, t := range tries {
		var got string
		switch t.Do {
		case "read":
			f, err := os.OpenFile(t.Arg, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err == nil {
				f.Close()
			}
			got = errName(err)
		case "content":
			b, err := os.ReadFile(t.Arg)
			got = errName(err)
			if err == nil {
				got = strconv.Quote(string(b))
			}
		case "write":
			f, err := os.OpenFile(t.Arg, os.O_WRONLY|os.O_CREATE|syscall.O_NONBLOCK, 0o600)
			if err == nil {
				f.Close()
			}
			got = errName(err)
		case "run":
			cmd := exec.Command(t.Arg, "-test.list", "^$")
			cmd.Env = []string{} // or it would be a probe again, and start itself for ever
			got = errName(cmd.Run())
		case "kill":
			pid, _ := strconv.Atoi(t.Arg)
			got = errName(syscall.Kill(pid, 0))
		case "unix":
			c, err := net.DialTimeout("unix", t.Arg, time.Second)
			if err == nil {
				c.Close()
			}
			got = errName(err)
		case "tcp":
			c, err := net.DialTimeout("tcp", t.Arg, 2*time.Second)
			if err == nil {
				c.Close()
			}
			got = errName(err)
		case "shm":
			_, err := unix.SysvShmGet(shmKey, 0, 0)
			got = errName(err)
		case "status":
			got = status[t.Arg]
		case "pid":
			got = strconv.Itoa(os.Getpid())
		case "list":
			entries, err := os.ReadDir(t.Arg)
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			got = strings.Join(names, " ")
			if err != nil {
				got = errName(err)
			}
		case "sleep":
			fmt.Println("sleeping=ok")
			time.Sleep(time.Minute)
		}
		fmt.Printf("%s=%s\n", t.Name, got)
	}
}

func outcomes(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			m[k] = v
		}
	}
	return m
}

func needRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("building a box needs root")
	}
}

// world is the host the box is built on: an add-on's folders and sockets, another's, and files of the
// device's, all open to everybody, so that only a box keeps them from the probe.
type world struct {
	base, bin, state, run, otherState, otherRun, data, at, probe string
	sleeper                                                      int
}

func mk(t *testing.T, path string, mode os.FileMode, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base, err := os.MkdirTemp("", "box")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	// Without a box, or in the compatible one, the scratch tries write to the machine's own folders.
	t.Cleanup(func() {
		for _, dir := range []string{"/tmp", "/dev/shm"} {
			_ = os.Remove(filepath.Join(dir, "x-"+filepath.Base(base)))
		}
	})
	// A file system of its own that allows device nodes, which /tmp often does not: without it the
	// control for them would show nothing.
	if err := unix.Mount("tmpfs", base, "tmpfs", unix.MS_NOSUID, "mode=0755"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Unmount(base, unix.MNT_DETACH) }) // before the removal: cleanups run backwards
	w := &world{base: base,
		bin: base + "/addons/me/bin", state: base + "/addons/me/state", run: base + "/run/me",
		otherState: base + "/addons/other/state", otherRun: base + "/run/other", data: base + "/data", at: base + "/root"}
	for _, d := range []string{base, w.bin, w.state, w.run, w.otherState, w.otherRun, w.data, w.at, w.run + "/etc",
		base + "/addons", base + "/addons/me", base + "/addons/other", base + "/run"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(w.bin, 0o777); err != nil { // so that only a read-only mount keeps it unchanged
		t.Fatal(err)
	}
	if err := os.Chown(w.state, probeUID, probeUID); err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	w.probe = mk(t, w.bin+"/probe", 0o755, string(self))
	mk(t, w.data+"/wifi.conf", 0o644, "psk=not-for-add-ons")
	mk(t, w.data+"/addons.log", 0o644, "a log")
	mk(t, w.otherState+"/secret", 0o644, "another add-on's")
	mk(t, w.run+"/etc/hosts", 0o644, "192.0.2.1 pinned.example\n")
	mk(t, w.run+"/etc/resolv.conf", 0o644, "nameserver 192.0.2.53\n")
	// A device node anybody may open, outside the box and, as on a stick, inside the add-on's folder.
	for _, p := range []string{w.data + "/node", w.state + "/node"} {
		if err := unix.Mknod(p, unix.S_IFCHR|0o666, int(unix.Mkdev(1, 3))); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{w.run + "/api.sock", w.otherRun + "/api.sock"} {
		l, err := net.Listen("unix", s)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		if err := os.Chmod(s, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// Another process of the same user, which only a process namespace hides.
	sleeper := exec.Command("sleep", "60")
	sleeper.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: probeUID, Gid: probeUID}}
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })
	w.sleeper = sleeper.Process.Pid
	// And shared memory anybody may open, which only an IPC namespace hides.
	id, err := unix.SysvShmGet(shmKey, 4096, unix.IPC_CREAT|0o666)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = unix.SysvShmCtl(id, unix.IPC_RMID, nil) })
	return w
}

func (w *world) root() *Root {
	return &Root{At: w.at,
		Binds: []Bind{
			{Path: w.bin, Exec: true},
			{Path: w.state, Write: true, Exec: true},
			{Path: w.run, Recursive: true},
		},
		Files: map[string][]byte{"/etc/passwd": []byte("addon:x:39005:39005::/:/bin/false\n")},
		Links: map[string]string{"/etc/hosts": w.run + "/etc/hosts", "/etc/resolv.conf": w.run + "/etc/resolv.conf"},
		TmpMB: 4, ShmMB: 4,
	}
}

func (w *world) config(t *testing.T, root *Root, strict bool, tries []try) Config {
	t.Helper()
	b, err := json.Marshal(tries)
	if err != nil {
		t.Fatal(err)
	}
	return Config{Path: w.probe, Dir: w.state, Env: []string{probeEnv + "=1", "PROBE=" + string(b)},
		UID: probeUID, GID: probeUID, Groups: []int{3003}, NProc: 128, Strict: strict, Root: root}
}

// boxed runs cfg in a box and returns what the probe said.
func boxed(t *testing.T, cfg Config, env ...string) (map[string]string, Report, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	l := New(cfg)
	cmd, err := l.Start(func(c *exec.Cmd) {
		c.Stdout, c.Stderr = &out, &errOut
		c.Env = append(c.Env, env...)
	})
	if err != nil {
		return nil, Report{}, err
	}
	report, err := l.Ready()
	werr := cmd.Wait()
	if err != nil {
		if out.Len() > 0 {
			t.Errorf("a program that could not be boxed ran all the same: %s", out.String())
		}
		return nil, report, err
	}
	if werr != nil {
		return nil, report, fmt.Errorf("%w: %s", werr, errOut.String())
	}
	return outcomes(out.String()), report, nil
}

// unboxed runs the probe as the same user with nothing around it: the negative control.
func unboxed(t *testing.T, w *world, tries []try) map[string]string {
	t.Helper()
	b, err := json.Marshal(tries)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(w.probe)
	cmd.Dir = w.state
	cmd.Env = []string{probeEnv + "=1", "PROBE=" + string(b)}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: probeUID, Gid: probeUID, Groups: []uint32{3003}}}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the probe without a box: %v", err)
	}
	return outcomes(string(out))
}

// claim is one try and how it goes in the strict box, in the compatible one, and with no box.
type claim struct {
	try
	strict, compatible, without string
}

func (w *world) claims(tcp string) []claim {
	sleeper := strconv.Itoa(w.sleeper)
	c := func(name, do, arg, strict, compatible, without string) claim {
		return claim{try{name, do, arg}, strict, compatible, without}
	}
	return []claim{
		// Files that are not the add-on's.
		c("wifi file", "read", w.data+"/wifi.conf", "ENOENT", "ok", "ok"),
		c("logs", "read", w.data+"/addons.log", "ENOENT", "ok", "ok"),
		c("another add-on's data", "read", w.otherState+"/secret", "ENOENT", "ok", "ok"),
		c("the system's programs", "read", "/bin/sh", "ENOENT", "ok", "ok"),
		c("another add-on's socket", "unix", w.otherRun+"/api.sock", "ENOENT", "ok", "ok"),
		c("its own program unchanged", "write", w.bin+"/added", "EROFS", "ok", "ok"),
		// Devices.
		c("a device node elsewhere", "read", w.data+"/node", "ENOENT", "ok", "ok"),
		c("a device node in its folder", "read", w.state+"/node", "EACCES", "ok", "ok"),
		c("the kernel's log", "read", "/dev/kmsg", "ENOENT", "", ""),
		c("memory", "read", "/dev/mem", "ENOENT", "", ""),
		c("the kernel's settings", "read", "/sys/kernel", "ENOENT", "ok", "ok"),
		// Other processes.
		c("another process in /proc", "read", "/proc/"+sleeper+"/status", "ENOENT", "ENOENT", "ok"),
		c("signalling another process", "kill", sleeper, "ESRCH", "ESRCH", "ok"),
		c("shared memory of others", "shm", "", "ENOENT", "ENOENT", "ok"),
		c("its pid", "pid", "", "1", "1", ""),
		// Privileges.
		c("effective capabilities", "status", "CapEff", "0000000000000000", "0000000000000000", ""),
		c("bounding set", "status", "CapBnd", "0000000000000000", "0000000000000000", ""),
		c("no new privileges", "status", "NoNewPrivs", "1", "1", "0"),
		c("the filter", "status", "Seccomp", "2", "2", "0"),
		// What is still allowed.
		c("own data", "write", w.state+"/kept", "ok", "ok", "ok"),
		c("own socket", "unix", w.run+"/api.sock", "ok", "ok", "ok"),
		c("own program", "run", w.probe, "ok", "ok", "ok"),
		c("null", "write", "/dev/null", "ok", "ok", "ok"),
		c("randomness", "read", "/dev/urandom", "ok", "ok", "ok"),
		c("scratch", "write", "/tmp/x-"+filepath.Base(w.base), "ok", "", ""),
		c("shared memory file", "write", "/dev/shm/x-"+filepath.Base(w.base), "ok", "", ""),
		c("its own process", "read", "/proc/self/status", "ok", "ok", "ok"),
		c("the loopback network", "tcp", tcp, "ok", "ok", "ok"),
	}
}

func TestEscape(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback here: %v", err)
	}
	defer l.Close()
	claims := w.claims(l.Addr().String())
	var tries []try
	for _, c := range claims {
		tries = append(tries, c.try)
	}
	for _, box := range []struct {
		name string
		cfg  Config
		want func(claim) string
	}{
		{"strict", w.config(t, w.root(), true, tries), func(c claim) string { return c.strict }},
		{"strict, root moved into place", func() Config {
			r := w.root()
			r.MoveRoot = true
			return w.config(t, r, true, tries)
		}(), func(c claim) string { return c.strict }},
		{"compatible", w.config(t, nil, false, tries), func(c claim) string { return c.compatible }},
		{"no box", Config{}, func(c claim) string { return c.without }},
	} {
		t.Run(box.name, func(t *testing.T) {
			var got map[string]string
			if box.name == "no box" {
				got = unboxed(t, w, tries)
			} else {
				var report Report
				var err error
				got, report, err = boxed(t, box.cfg)
				if err != nil {
					t.Fatal(err)
				}
				if len(report.Missing) > 0 {
					t.Errorf("this kernel lacks %v", report.Missing)
				}
			}
			for _, c := range claims {
				if want := box.want(c); want != "" && got[c.Name] != want {
					t.Errorf("%s: %s, want %s", c.Name, got[c.Name], want)
				}
				t.Logf("%-32s %s", c.Name, got[c.Name])
			}
		})
	}
}

// A strict box's /proc says nothing of the device, its names come from the daemon's copies, and what it
// sees of /dev is short.
func TestStrictRootContents(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	dev, sys := w.base+"/dev", w.base+"/sys"
	for name, minor := range map[string]uint32{"null": 3, "zero": 5, "full": 7, "random": 8, "urandom": 9} {
		if err := os.MkdirAll(dev+"/dri", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mknod(dev+"/"+name, unix.S_IFCHR|0o666, int(unix.Mkdev(1, minor))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"card0", "renderD128", "controlD64"} {
		if err := unix.Mknod(dev+"/dri/"+name, unix.S_IFCHR|0o666, int(unix.Mkdev(1, 3))); err != nil {
			t.Fatal(err)
		}
	}
	mk(t, sys+"/devices/system/cpu/online", 0o644, "0-3\n")
	mk(t, sys+"/devices/platform/gpu/drm/card0/dev", 0o644, "1:3\n")
	mk(t, sys+"/devices/platform/gpu/uevent", 0o644, "DRIVER=gpu\n")
	mk(t, sys+"/kernel/secret", 0o644, "x")
	for link, target := range map[string]string{"dev/char/1:3": "../../devices/platform/gpu/drm/card0",
		"class/drm/card0": "../../devices/platform/gpu/drm/card0", "devices/platform/gpu/drm/card0/device": "../.."} {
		if err := os.MkdirAll(filepath.Dir(sys+"/"+link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, sys+"/"+link); err != nil {
			t.Fatal(err)
		}
	}
	tries := []try{
		{"dev", "list", "/dev"},
		{"dri", "list", "/dev/dri"},
		{"cmdline", "content", "/proc/cmdline"},
		{"hosts", "content", "/etc/hosts"},
		{"resolv", "content", "/etc/resolv.conf"},
		{"gpu", "content", sys + "/dev/char/1:3/device/uevent"},
		{"cpu", "content", sys + "/devices/system/cpu/online"},
		{"sys", "read", sys + "/kernel/secret"},
		{"root", "write", "/added"},
		{"new in dev", "write", "/dev/added"},
	}
	root := w.root()
	root.DRM = true
	got, report, err := boxed(t, w.config(t, root, true, tries), "TEST_DEVDIR="+dev, "TEST_SYSDIR="+sys)
	if err != nil || len(report.Missing) > 0 {
		t.Fatal(err, report.Missing)
	}
	for name, want := range map[string]string{
		"dev": "dri fd full null random shm stderr stdin stdout urandom zero", "dri": "card0 renderD128",
		"cmdline": `""`, "hosts": `"192.0.2.1 pinned.example\n"`, "resolv": `"nameserver 192.0.2.53\n"`,
		"gpu": `"DRIVER=gpu\n"`, "cpu": `"0-3\n"`, "sys": "ENOENT", "root": "EROFS", "new in dev": "EROFS",
	} {
		if got[name] != want {
			t.Errorf("%s: %s, want %s", name, got[name], want)
		}
	}
	// Without DRM there are no graphics nodes and nothing of /sys.
	root = w.root()
	got, _, err = boxed(t, w.config(t, root, true, tries), "TEST_DEVDIR="+dev, "TEST_SYSDIR="+sys)
	if err != nil {
		t.Fatal(err)
	}
	if got["dri"] != "ENOENT" || got["cpu"] != "ENOENT" || got["gpu"] != "ENOENT" {
		t.Errorf("without graphics: dri %s, cpu %s, gpu %s", got["dri"], got["cpu"], got["gpu"])
	}
}

func TestNoNetwork(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback here: %v", err)
	}
	defer l.Close()
	tries := []try{{"tcp", "tcp", l.Addr().String()}, {"socket", "unix", w.run + "/api.sock"}}
	for _, noNet := range []bool{true, false} {
		cfg := w.config(t, w.root(), true, tries)
		cfg.NoNetwork = noNet
		got, _, err := boxed(t, cfg)
		if err != nil {
			t.Fatal(err)
		}
		want := "ok"
		if noNet {
			want = "ENETUNREACH"
		}
		if got["tcp"] != want || got["socket"] != "ok" {
			t.Errorf("no network %t: tcp %s (want %s), its own socket %s", noNet, got["tcp"], want, got["socket"])
		}
	}
}

// ---- The system call filter, as root, so that nothing but the filter refuses ----

type call struct {
	name string
	args [6]uintptr
	// filtered is what it answers under the strict filter; compatible "" means the same there, and
	// anything else is what it answers there instead ("open": as without a filter).
	filtered, compatible string
}

func calls() []call {
	nothing, err := unix.BytePtrFromString("/nonexistent-for-the-probe")
	if err != nil {
		panic(err)
	}
	p := uintptr(unsafe.Pointer(nothing))
	gone := ^uintptr(0) // -1
	const nobody = 999999999
	c := func(name, filtered string, args ...uintptr) call {
		x := call{name: name, filtered: filtered}
		copy(x.args[:], args)
		return x
	}
	strictOnly := func(x call) call { x.compatible = "open"; return x }
	return []call{
		c("mount", "EPERM", p, p, p, 0, 0), c("umount2", "EPERM", p, 0), c("pivot_root", "EPERM", p, p),
		c("chroot", "EPERM", p), c("open_tree", "EPERM", gone, p, 0), c("move_mount", "EPERM", gone, p, gone, p, 0),
		c("fsopen", "EPERM", p, 0), c("fsconfig", "EPERM", gone, 0, 0, 0, 0), c("fsmount", "EPERM", gone, 0, 0),
		c("fspick", "EPERM", gone, p, 0), c("mount_setattr", "EPERM", gone, p, 0, 0, 0),
		c("open_by_handle_at", "EPERM", gone, 0, 0), c("name_to_handle_at", "EPERM", gone, p, 0, 0, 0),
		c("setns", "EPERM", gone, 0), c("ptrace", "EPERM", 16 /* attach */, nobody, 0, 0),
		c("process_vm_readv", "EPERM", nobody, 0, 0, 0, 0, 1), c("process_vm_writev", "EPERM", nobody, 0, 0, 0, 0, 1),
		c("kcmp", "EPERM", nobody, nobody, 0, 0, 0), c("pidfd_getfd", "EPERM", gone, 0, 0),
		c("init_module", "EPERM", 0, 0, p), c("finit_module", "EPERM", gone, p, 0), c("delete_module", "EPERM", p, 0),
		c("kexec_load", "EPERM", 0, 0, 0, 0xffff), c("kexec_file_load", "EPERM", gone, gone, 0, 0, 0xffff),
		c("reboot", "EPERM", 0, 0, 0, 0), c("swapon", "EPERM", p, 0), c("swapoff", "EPERM", p),
		c("bpf", "EPERM", 5 /* prog load */, 0, 0), c("perf_event_open", "EPERM", 0, 0, gone, gone, 0),
		c("keyctl", "EPERM", 0 /* get keyring */, ^uintptr(2), 0), c("add_key", "EPERM", 0, 0, 0, 0, 0),
		c("request_key", "EPERM", 0, 0, 0, 0), c("userfaultfd", "EPERM", 0), c("syslog", "EPERM", 10, 0, 0),
		c("fanotify_init", "EPERM", 0, 0), c("acct", "EPERM", p), c("quotactl", "EPERM", 0, p, 0, 0),
		c("iopl", "EPERM", 0), c("ioperm", "EPERM", 0, 1, 0), c("set_mempolicy", "EPERM", 0, 0, 0),
		c("mbind", "EPERM", 0, 0, 0, 0, 0, 0), c("migrate_pages", "EPERM", nobody, 0, 0, 0),
		c("move_pages", "EPERM", nobody, 0, 0, 0, 0, 0),
		c("settimeofday", "EPERM", 0, 0), c("adjtimex", "EPERM", 0), c("clock_settime", "EPERM", 99, 0),
		c("clock_adjtime", "EPERM", 99, 0), c("sethostname", "EPERM", 0, 1000), c("setdomainname", "EPERM", 0, 1000),
		c("clone3", "ENOSYS", 0, 0), c("io_uring_setup", "ENOSYS", 1, 0), c("io_uring_enter", "ENOSYS", gone, 0, 0, 0, 0, 0),
		c("io_uring_register", "ENOSYS", gone, 0, 0, 0),
		// Arguments. A clone that shares the file system with a new mount namespace is never made, filter or none.
		c("clone", "EPERM", unix.CLONE_NEWNS|unix.CLONE_FS, 0, 0, 0, 0),
		c("unshare", "EPERM", unix.CLONE_NEWNS),
		c("ioctl", "EPERM", 0, tiocSTI, 0),
		strictOnly(c("personality", "EPERM", 0x0040000 /* no address randomising */)),
		strictOnly(c("socket", "EPERM", unix.AF_INET, unix.SOCK_RAW, unix.IPPROTO_ICMP)),
		strictOnly(c("socket", "EAFNOSUPPORT", unix.AF_PACKET, unix.SOCK_RAW, 0)),
		strictOnly(c("socket", "EPERM", unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_NETFILTER)),
		strictOnly(c("socket", "EAFNOSUPPORT", unix.AF_ALG, unix.SOCK_SEQPACKET, 0)),
	}
}

// filterProbe puts the named filter on a thread, unless it is "none", and makes every call from it.
func filterProbe(mode string) {
	runtime.LockOSThread()
	list := calls()
	arch := map[string]uint32{"arm": auditARM, "arm64": auditARM64, "amd64": auditAMD64}[runtime.GOARCH]
	if mode != "none" {
		if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
			fmt.Println("filter=" + err.Error())
			return
		}
		lacks := ""
		if err := installFilter(Config{Strict: mode == "strict"}, func(s string) { lacks = s }); err != nil || lacks != "" {
			fmt.Println("filter=not installed", lacks, err)
			return
		}
	}
	for i, c := range list {
		nr := numbers[c.name].on(arch)
		if nr == none {
			continue
		}
		r, _, errno := syscall.RawSyscall6(uintptr(nr), c.args[0], c.args[1], c.args[2], c.args[3], c.args[4], c.args[5])
		got := "ok"
		if errno != 0 {
			got = errName(errno)
		} else if c.name == "socket" || c.name == "userfaultfd" || c.name == "fanotify_init" {
			_ = syscall.Close(int(r))
		}
		fmt.Printf("%d=%s\n", i, got)
	}
}

func runFilterProbe(t *testing.T, mode string) map[string]string {
	t.Helper()
	cmd := exec.Command("/proc/self/exe")
	cmd.Env = []string{filterEnv + "=" + mode}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the filter probe (%s): %v: %s", mode, err, out)
	}
	got := outcomes(string(out))
	if e, ok := got["filter"]; ok {
		t.Skipf("no filter here: %s", e)
	}
	return got
}

func TestFilterInTheKernel(t *testing.T) {
	needRoot(t)
	without, strict, compatible := runFilterProbe(t, "none"), runFilterProbe(t, "strict"), runFilterProbe(t, "compatible")
	arch := map[string]uint32{"arm": auditARM, "arm64": auditARM64, "amd64": auditAMD64}[runtime.GOARCH]
	proven, unproven := 0, []string{}
	for i, c := range calls() {
		k := strconv.Itoa(i)
		if numbers[c.name].on(arch) == none {
			continue
		}
		label := fmt.Sprintf("%s%v", c.name, c.args[:3])
		if c.name != "socket" && c.name != "ioctl" && c.name != "unshare" && c.name != "clone" && c.name != "personality" {
			label = c.name
		}
		if strict[k] != c.filtered {
			t.Errorf("%s under the strict filter: %s, want %s", label, strict[k], c.filtered)
		}
		want := c.filtered
		if c.compatible == "open" {
			want = without[k]
		}
		if compatible[k] != want {
			t.Errorf("%s under the compatible filter: %s, want %s", label, compatible[k], want)
		}
		// The control: without the filter the kernel answers otherwise, so the refusal is the filter's.
		if without[k] != c.filtered {
			proven++
		} else {
			unproven = append(unproven, label+" ("+without[k]+")")
		}
		t.Logf("%-40s without %-13s compatible %-13s strict %s", label, without[k], compatible[k], strict[k])
	}
	t.Logf("%d refusals are the filter's own; the kernel here answers the same without it for: %v", proven, unproven)
	if proven < 50 {
		t.Errorf("only %d refusals shown to be the filter's", proven)
	}
}

// ---- Kernels that lack parts, and a refusal that is not that ----

// deny puts on this thread, and so on what it starts, a filter that answers errno for one call whose
// first argument has a bit of mask (flags), or, for prctl, is mask (an option).
func deny(t *testing.T, nr uintptr, mask uint32, errno uint32) {
	compare := uint16(opJSET)
	if nr == unix.SYS_PRCTL {
		compare = opJEQ
	}
	code := []unix.SockFilter{
		{Code: opLoad, K: offNr},
		{Code: opJEQ, K: uint32(nr), Jf: 3},
		{Code: opLoad, K: offArg0},
		{Code: compare, K: mask, Jf: 1},
		{Code: opRet, K: retErrno | errno},
		{Code: opRet, K: retAllow},
	}
	prog := unix.SockFprog{Len: uint16(len(code)), Filter: &code[0]}
	_, _, e := syscall.Syscall(syscall.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&prog)))
	if e != 0 {
		t.Errorf("the stand-in filter: %v", e)
	}
}

func TestKernelsThatLackParts(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	tries := []try{{"pid", "pid", ""}, {"seccomp", "status", "Seccomp"}, {"wifi", "read", w.data + "/wifi.conf"}}
	einval, eperm := uint32(unix.EINVAL), uint32(unix.EPERM)
	for _, c := range []struct {
		name    string
		nr      uintptr
		mask    uint32
		errno   uint32
		missing []string
		refused bool
		pid     string
		seccomp string
	}{
		{name: "no user namespaces (the Show 5)", nr: unix.SYS_UNSHARE, mask: unix.CLONE_NEWUSER, errno: einval, pid: "1", seccomp: "2"},
		{name: "no user namespaces, clone", nr: unix.SYS_CLONE, mask: unix.CLONE_NEWUSER, errno: einval, pid: "1", seccomp: "2"},
		{name: "no process namespaces", nr: unix.SYS_CLONE, mask: unix.CLONE_NEWPID, errno: einval, missing: []string{"process namespace"}, seccomp: "2"},
		{name: "no IPC namespaces", nr: unix.SYS_UNSHARE, mask: unix.CLONE_NEWIPC, errno: einval, missing: []string{"IPC namespace"}, pid: "1", seccomp: "2"},
		{name: "no network namespaces", nr: unix.SYS_UNSHARE, mask: unix.CLONE_NEWNET, errno: einval, missing: []string{"network namespace"}, pid: "1", seccomp: "2"},
		// The stand-in is itself a filter, which is why the status still says 2.
		{name: "no seccomp filters", nr: unix.SYS_PRCTL, mask: unix.PR_SET_SECCOMP, errno: einval, missing: []string{"seccomp filter"}, pid: "1", seccomp: "2"},
		{name: "namespaces refused", nr: unix.SYS_UNSHARE, mask: unix.CLONE_NEWIPC, errno: eperm, refused: true},
		{name: "mount namespaces refused", nr: unix.SYS_CLONE, mask: unix.CLONE_NEWNS, errno: eperm, refused: true},
		{name: "no mount namespaces", nr: unix.SYS_CLONE, mask: unix.CLONE_NEWNS, errno: einval, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			done := make(chan struct{})
			go func() {
				defer close(done)
				runtime.LockOSThread() // the thread keeps the stand-in filter, and ends with this goroutine
				deny(t, c.nr, c.mask, c.errno)
				cfg := w.config(t, w.root(), true, tries)
				cfg.NoNetwork = c.mask == unix.CLONE_NEWNET
				got, report, err := boxed(t, cfg)
				var setup *SetupError
				if c.refused {
					if !errors.As(err, &setup) {
						t.Errorf("started with %v (%v), want it not started", got, err)
					}
					t.Log(err)
					return
				}
				if err != nil {
					t.Error(err)
					return
				}
				if !slices.Equal(report.Missing, c.missing) {
					t.Errorf("missing %q, want %q", report.Missing, c.missing)
				}
				if c.pid != "" && got["pid"] != c.pid || got["seccomp"] != c.seccomp || got["wifi"] != "ENOENT" {
					t.Errorf("pid %s, seccomp %s, the wifi file %s", got["pid"], got["seccomp"], got["wifi"])
				}
			}()
			<-done
		})
	}
}

// A box that cannot be built runs nothing.
func TestFailsClosed(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	tries := []try{{"pid", "pid", ""}}
	for name, change := range map[string]func(*Config){
		"a missing file": func(c *Config) { c.Root.Binds = append(c.Root.Binds, Bind{Path: w.base + "/not-there"}) },
		"a link for a folder": func(c *Config) {
			if err := os.Symlink(w.data, w.base+"/link"); err != nil && !errors.Is(err, os.ErrExist) {
				t.Fatal(err)
			}
			c.Root.Binds = append(c.Root.Binds, Bind{Path: w.base + "/link"})
		},
		"no place to build": func(c *Config) { c.Root.At = w.base + "/not-there" },
		"root as the user":  func(c *Config) { c.UID = 0 },
		"root as a group":   func(c *Config) { c.Groups = []int{0} },
		"no program":        func(c *Config) { c.Path = w.bin + "/not-there" },
	} {
		cfg := w.config(t, w.root(), true, tries)
		change(&cfg)
		got, _, err := boxed(t, cfg)
		var setup *SetupError
		if !errors.As(err, &setup) {
			t.Errorf("%s: started with %v (%v), want it not started", name, got, err)
			continue
		}
		t.Logf("%s: %v", name, err)
	}
}

// ---- The daemon dying takes the box with it ----

func standInDaemon(cfg string) {
	var c Config
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		return
	}
	runtime.LockOSThread()
	l := New(c)
	cmd, err := l.Start(func(*exec.Cmd) {})
	if err != nil {
		fmt.Println("error=" + err.Error())
		return
	}
	if _, err := l.Ready(); err != nil {
		fmt.Println("error=" + err.Error())
		return
	}
	fmt.Printf("pid=%d\n", cmd.Process.Pid)
	os.Exit(0) // as a daemon that crashed: nothing is stopped or waited for
}

func TestDaemonDeathEndsTheBox(t *testing.T) {
	needRoot(t)
	w := newWorld(t)
	cfg := w.config(t, w.root(), true, []try{{"s", "sleep", ""}})
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/proc/self/exe")
	cmd.Env = []string{daemonEnv + "=" + string(b)}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(outcomes(string(out))["pid"])
	if err != nil {
		t.Fatalf("no pid: %s", out)
	}
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil || strings.Contains(string(st), ") Z ") {
			return
		}
		if time.Now().After(end) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the boxed program outlived its daemon")
		}
	}
}
