//go:build linux

package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The child's descriptors: the Config comes in on one, and what could not be done goes out on the
// other, which closes by itself when the program takes over.
const (
	configFD = 3
	statusFD = 4
)

// ChildMain builds the box and runs the program in this process's place. It returns only when that
// did not work, having said why to the daemon; the caller exits.
func ChildMain() {
	// Namespaces, the capability bounding set, no_new_privs and the filter belong to a thread, and
	// execve keeps those of the thread that calls it.
	runtime.LockOSThread()
	status := os.NewFile(statusFD, "sandbox-status")
	if err := child(status); err != nil {
		fmt.Fprintf(status, "error %v\n", err)
		fmt.Fprintf(os.Stderr, "sandbox: %v\n", err)
	}
}

func child(status *os.File) error {
	if os.Geteuid() != 0 {
		return errors.New("building a box needs root")
	}
	if _, err := unix.FcntlInt(statusFD, unix.F_SETFD, unix.FD_CLOEXEC); err != nil {
		return fmt.Errorf("no status pipe: %w", err)
	}
	f := os.NewFile(configFD, "sandbox-config")
	var cfg Config
	err := json.NewDecoder(f).Decode(&cfg)
	f.Close()
	if err != nil {
		return fmt.Errorf("reading the configuration: %w", err)
	}
	if cfg.UID <= 0 || cfg.GID <= 0 || slices.Contains(cfg.Groups, 0) {
		return fmt.Errorf("a box is never for root: user %d, group %d, other groups %v", cfg.UID, cfg.GID, cfg.Groups)
	}
	missing := func(what string) { fmt.Fprintf(status, "missing %s\n", what) }
	// The last capability this kernel knows, read while /proc is certainly there.
	last := lastCapability()

	if err := enterNamespaces(cfg, missing); err != nil {
		return err
	}
	if err := buildFileSystem(cfg); err != nil {
		return err
	}
	if err := limit(cfg); err != nil {
		return err
	}
	if err := cloexecAbove(2); err != nil {
		return fmt.Errorf("closing inherited descriptors: %w", err)
	}
	if err := dropBounding(last); err != nil {
		return err
	}
	// syscall's, not unix's: they apply to every thread of the process.
	if err := syscall.Setgroups(cfg.Groups); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(cfg.GID); err != nil {
		return fmt.Errorf("setgid(%d): %w", cfg.GID, err)
	}
	if err := syscall.Setuid(cfg.UID); err != nil {
		return fmt.Errorf("setuid(%d): %w", cfg.UID, err)
	}
	if unix.Getuid() != cfg.UID || unix.Geteuid() != cfg.UID || unix.Getgid() != cfg.GID || unix.Getegid() != cfg.GID {
		return errors.New("the user did not change")
	}
	if err := unix.Chdir(cfg.Dir); err != nil {
		return fmt.Errorf("its folder %s: %w", cfg.Dir, err)
	}
	// Changing user clears the parent death signal, so it is set afterwards, and a daemon that died
	// before it was set is seen by its end of the status pipe being closed.
	if err := unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0); err != nil {
		return fmt.Errorf("parent death signal: %w", err)
	}
	fds := []unix.PollFd{{Fd: statusFD}}
	if n, err := unix.Poll(fds, 0); err == nil && n > 0 && fds[0].Revents&unix.POLLERR != 0 {
		return errors.New("the daemon ended while the box was being built")
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	if err := installFilter(cfg, missing); err != nil {
		return err
	}
	err = syscall.Exec(cfg.Path, append([]string{cfg.Path}, cfg.Args...), cfg.Env)
	return fmt.Errorf("running %s: %w", cfg.Path, err)
}

// unknownToKernel is what unshare answers for a kind of namespace the kernel was built without. A
// refusal (EPERM) is not that: something said no, and the program is not run without it.
func unknownToKernel(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP)
}

func enterNamespaces(cfg Config, missing func(string)) error {
	type ns struct {
		name string
		flag int
	}
	want := []ns{{"IPC namespace", unix.CLONE_NEWIPC}, {"UTS namespace", unix.CLONE_NEWUTS}}
	if cfg.NoNetwork {
		want = append(want, ns{"network namespace", unix.CLONE_NEWNET})
	}
	for _, n := range want {
		if err := unix.Unshare(n.flag); err != nil {
			if !unknownToKernel(err) {
				return fmt.Errorf("%s: %w", n.name, err)
			}
			// A program that is to have no network gets no internet sockets instead: the filter refuses
			// them when the daemon asks it to.
			missing(n.name)
		}
	}
	return nil
}

func limit(cfg Config) error {
	set := func(what string, res int, v uint64) error {
		if err := unix.Setrlimit(res, &unix.Rlimit{Cur: v, Max: v}); err != nil {
			return fmt.Errorf("limiting its %s: %w", what, err)
		}
		return nil
	}
	if cfg.NProc > 0 {
		if err := set("processes", unix.RLIMIT_NPROC, uint64(cfg.NProc)); err != nil {
			return err
		}
	}
	if cfg.AddressMB > 0 {
		if err := set("address space", unix.RLIMIT_AS, uint64(cfg.AddressMB)<<20); err != nil {
			return err
		}
	}
	if cfg.Strict {
		return set("core dumps", unix.RLIMIT_CORE, 0)
	}
	return nil
}

func lastCapability() int {
	if b, err := os.ReadFile("/proc/sys/kernel/cap_last_cap"); err == nil {
		for len(b) > 0 && (b[len(b)-1] < '0' || b[len(b)-1] > '9') {
			b = b[:len(b)-1]
		}
		if n, err := strconv.Atoi(string(b)); err == nil && n > 0 && n < 64 {
			return n
		}
	}
	return 63
}

// dropBounding empties the capability bounding set and the ambient set of this thread, so nothing it
// runs can ever have a capability again.
func dropBounding(last int) error {
	for c := 0; c <= last; c++ {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0); err != nil && !errors.Is(err, unix.EINVAL) {
			return fmt.Errorf("dropping capability %d: %w", c, err)
		}
	}
	// Ambient capabilities came with Linux 4.3; an older kernel has none to clear.
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil && !errors.Is(err, unix.EINVAL) {
		return fmt.Errorf("clearing ambient capabilities: %w", err)
	}
	return nil
}

// cloexecAbove marks every descriptor above n to close when the program takes over.
func cloexecAbove(n int) error {
	d, err := os.Open("/proc/self/fd")
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		fd, err := strconv.Atoi(name)
		if err != nil || fd <= n {
			continue
		}
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC); err != nil && !errors.Is(err, unix.EBADF) {
			return fmt.Errorf("descriptor %d: %w", fd, err)
		}
	}
	return nil
}

// installFilter puts the system call filter on this thread. A kernel without seccomp filters, or an
// architecture there is no filter for, is named as missing.
func installFilter(cfg Config, missing func(string)) error {
	arches := filterArches()
	// With no program to load, a kernel that has filters answers that the address is bad.
	_, _, errno := syscall.Syscall(syscall.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, 0)
	if arches == nil || errno != syscall.EFAULT {
		missing("seccomp filter")
		return nil
	}
	code := build(filterSpec{strict: cfg.Strict, noIPv6: cfg.NoIPv6, arches: arches})
	filter := make([]unix.SockFilter, len(code))
	for i, c := range code {
		filter[i] = unix.SockFilter{Code: c.Code, Jt: c.Jt, Jf: c.Jf, K: c.K}
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	// syscall.Syscall with the pointer turned uintptr in the call itself, which keeps what it points
	// at in place for the call (unsafe.Pointer rule 4).
	_, _, errno = syscall.Syscall(syscall.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER,
		uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(filter)
	if errno != 0 {
		return fmt.Errorf("installing the system call filter: %w", errno)
	}
	return nil
}
