//go:build linux

package sandbox

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// The host's folders the box is made from; variables for tests.
var (
	devDir = "/dev"
	sysDir = "/sys"
)

// Parts of /proc that say something of the whole device and are masked in a box with a root of its
// own: the kernel command line holds the serial number on these devices.
var maskedProc = []string{"cmdline", "keys", "key-users", "kmsg", "kallsyms", "sysrq-trigger", "timer_list", "iomem", "ioports"}

// buildFileSystem gives the program its view of the file system, in the mount namespace the daemon
// started this process in.
func buildFileSystem(cfg Config) error {
	// Nothing mounted here may reach the host: private for a root of its own, and following the host
	// (so a tmpfs or a stick mounted later shows) but never back for the device's own.
	propagation := uintptr(unix.MS_REC | unix.MS_SLAVE)
	if cfg.Root != nil {
		propagation = unix.MS_REC | unix.MS_PRIVATE
	}
	ours, err := os.Readlink("/proc/self/ns/mnt")
	if err != nil {
		return fmt.Errorf("the mount namespace: %w", err)
	}
	// The daemon's is its parent's; a box without one of its own would change the device's mounts.
	if theirs, err := os.Readlink("/proc/" + strconv.Itoa(os.Getppid()) + "/ns/mnt"); os.Getppid() > 0 && err == nil && theirs == ours {
		return errors.New("no mount namespace of its own")
	}
	if err := unix.Mount("", "/", "", propagation, ""); err != nil {
		return fmt.Errorf("separating its mounts: %w", err)
	}
	if cfg.Root != nil {
		return buildRoot(cfg.Root)
	}
	if os.Getpid() != 1 { // no process namespace: the device's /proc stays the right one
		return nil
	}
	return mountProc("/proc")
}

func mountProc(at string) error {
	if err := unix.Mount("proc", at, "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("mounting its own /proc: %w", err)
	}
	return nil
}

func tmpfs(at string, flags uintptr, opts string) error {
	if err := os.MkdirAll(at, 0o755); err != nil {
		return err
	}
	if err := unix.Mount("tmpfs", at, "tmpfs", flags, opts); err != nil {
		return fmt.Errorf("mounting %s: %w", at, err)
	}
	return nil
}

func buildRoot(r *Root) error {
	// The files are made as this process, and the program that reads them is another user.
	unix.Umask(0o022)
	at := r.At
	if st, err := os.Lstat(at); err != nil || !st.IsDir() {
		return fmt.Errorf("the folder to build on, %s, is not one: %v", at, err)
	}
	if err := tmpfs(at, unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=4m"); err != nil {
		return err
	}
	in := func(p string) string { return filepath.Join(at, p) }

	if err := buildDev(in("dev"), r); err != nil {
		return err
	}
	if err := tmpfs(in("tmp"), unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, sizeOpt(r.TmpMB, 16)+",mode=1777"); err != nil {
		return err
	}
	if r.DRM {
		if err := buildSys(in, r); err != nil {
			return err
		}
	}
	// Outer folders before what is inside them.
	binds := slices.Clone(r.Binds)
	slices.SortStableFunc(binds, func(a, b Bind) int { return cmp.Compare(len(a.Path), len(b.Path)) })
	for _, b := range binds {
		if err := bind(b.Path, in(b.Path), b); err != nil {
			return err
		}
	}
	for path, content := range r.Files {
		if err := os.MkdirAll(filepath.Dir(in(path)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(in(path), content, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
	}
	for path, target := range r.Links {
		if err := os.MkdirAll(filepath.Dir(in(path)), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(target, in(path)); err != nil {
			return fmt.Errorf("linking %s: %w", path, err)
		}
	}
	if err := os.MkdirAll(in("proc"), 0o555); err != nil {
		return err
	}
	if err := mountProc(in("proc")); err != nil {
		return err
	}
	for _, name := range maskedProc {
		p := in("proc/" + name)
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if err := unix.Mount(in("dev/null"), p, "", unix.MS_BIND, ""); err != nil {
			return fmt.Errorf("masking /proc/%s: %w", name, err)
		}
	}
	if err := enterRoot(at, r.MoveRoot); err != nil {
		return err
	}
	if err := unix.Mount("", "/", "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
		return fmt.Errorf("making its root read-only: %w", err)
	}
	return nil
}

func sizeOpt(mb, otherwise int) string {
	if mb <= 0 {
		mb = otherwise
	}
	return "size=" + strconv.Itoa(mb) + "m"
}

// enterRoot makes at the root and lets go of the host's. pivot_root refuses to move away from an
// initramfs, where the new root is moved over the old one instead, as switch_root does.
func enterRoot(at string, move bool) error {
	if !move {
		old := filepath.Join(at, ".host")
		if err := os.Mkdir(old, 0o700); err != nil {
			return err
		}
		err := unix.PivotRoot(at, old)
		if err == nil {
			if err := unix.Chdir("/"); err != nil {
				return err
			}
			if err := unix.Unmount("/.host", unix.MNT_DETACH); err != nil {
				return fmt.Errorf("letting go of the host's root: %w", err)
			}
			return os.Remove("/.host")
		}
		if !errors.Is(err, unix.EINVAL) {
			return fmt.Errorf("pivot_root: %w", err)
		}
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	if err := unix.Chdir(at); err != nil {
		return err
	}
	if err := unix.Mount(".", "/", "", unix.MS_MOVE, ""); err != nil {
		return fmt.Errorf("moving its root into place: %w", err)
	}
	if err := unix.Chroot("."); err != nil {
		return fmt.Errorf("chroot: %w", err)
	}
	return unix.Chdir("/")
}

// bind mounts the host's src at dst with what b allows. Links on the way to src are the host's own,
// root's; src itself must not be one, and is held open while it is mounted so it cannot be swapped.
func bind(src, dst string, b Bind) error {
	parent, err := filepath.EvalSymlinks(filepath.Dir(src))
	if err == nil {
		src = filepath.Join(parent, filepath.Base(src))
	}
	fd, err := unix.Open(src, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if b.Optional && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("bind %s: %w", b.Path, err)
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("bind %s: %w", b.Path, err)
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		return fmt.Errorf("bind %s: it is a symbolic link", b.Path)
	case unix.S_IFDIR:
		err = os.MkdirAll(dst, 0o755)
	default:
		err = mountPoint(dst)
	}
	if err != nil {
		return fmt.Errorf("bind %s: %w", b.Path, err)
	}
	flags := uintptr(unix.MS_BIND)
	if b.Recursive {
		flags |= unix.MS_REC
	}
	if err := unix.Mount("/proc/self/fd/"+strconv.Itoa(fd), dst, "", flags, ""); err != nil {
		return fmt.Errorf("bind %s: %w", b.Path, err)
	}
	flags = unix.MS_BIND | unix.MS_REMOUNT | unix.MS_NOSUID | unix.MS_NODEV
	if !b.Write {
		flags |= unix.MS_RDONLY
	}
	if !b.Exec {
		flags |= unix.MS_NOEXEC
	}
	if err := unix.Mount("", dst, "", flags, ""); err != nil {
		return fmt.Errorf("bind %s: restricting it: %w", b.Path, err)
	}
	return nil
}

func mountPoint(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// bindDevice puts the host's device node at dst, with the owner and mode it has there.
func bindDevice(src, dst string) error {
	if err := mountPoint(dst); err != nil {
		return err
	}
	if err := unix.Mount(src, dst, "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("device %s: %w", src, err)
	}
	if err := unix.Mount("", dst, "", unix.MS_BIND|unix.MS_REMOUNT|unix.MS_NOSUID|unix.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("device %s: restricting it: %w", src, err)
	}
	return nil
}

// driNodes are the graphics nodes of the host: cards and render nodes, character devices only.
func driNodes() []string {
	entries, err := os.ReadDir(filepath.Join(devDir, "dri"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "card") && !strings.HasPrefix(e.Name(), "renderD") {
			continue
		}
		if e.Type()&fs.ModeCharDevice != 0 {
			out = append(out, e.Name())
		}
	}
	return out
}

// buildDev makes /dev: the harmless nodes, the graphics nodes when asked, and its own /dev/shm.
func buildDev(dev string, r *Root) error {
	if err := tmpfs(dev, unix.MS_NOSUID|unix.MS_NOEXEC, "mode=0755,size=64k"); err != nil {
		return err
	}
	for _, name := range []string{"null", "zero", "full", "random", "urandom"} {
		if err := bindDevice(filepath.Join(devDir, name), filepath.Join(dev, name)); err != nil {
			return err
		}
	}
	if r.DRM {
		for _, name := range driNodes() {
			if err := bindDevice(filepath.Join(devDir, "dri", name), filepath.Join(dev, "dri", name)); err != nil {
				return err
			}
		}
	}
	for link, target := range map[string]string{"fd": "/proc/self/fd", "stdin": "/proc/self/fd/0", "stdout": "/proc/self/fd/1", "stderr": "/proc/self/fd/2"} {
		if err := os.Symlink(target, filepath.Join(dev, link)); err != nil {
			return err
		}
	}
	if err := tmpfs(filepath.Join(dev, "shm"), unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, sizeOpt(r.ShmMB, 16)+",mode=1777"); err != nil {
		return err
	}
	// Read-only for its list of names; a device node is written to as before.
	if err := unix.Mount("", dev, "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("making /dev read-only: %w", err)
	}
	return nil
}

// buildSys puts into the new root the parts of /sys the graphics libraries read: the processors, and
// for each graphics node the links that lead to it and its device's folder.
func buildSys(in func(string) string, r *Root) error {
	ro := Bind{Optional: true}
	cpu := filepath.Join(sysDir, "devices/system/cpu")
	if err := bind(cpu, in(cpu), ro); err != nil {
		return err
	}
	link := func(path string) error {
		target, err := os.Readlink(path)
		if err != nil {
			return nil // not there on this kernel
		}
		if err := os.MkdirAll(filepath.Dir(in(path)), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(target, in(path)); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		return nil
	}
	devices := map[string]bool{}
	for _, name := range driNodes() {
		var st unix.Stat_t
		if unix.Stat(filepath.Join(devDir, "dri", name), &st) != nil {
			continue
		}
		byNumber := filepath.Join(sysDir, "dev/char", fmt.Sprintf("%d:%d", unix.Major(uint64(st.Rdev)), unix.Minor(uint64(st.Rdev))))
		if err := link(byNumber); err != nil {
			return err
		}
		if err := link(filepath.Join(sysDir, "class/drm", name)); err != nil {
			return err
		}
		node, err := filepath.EvalSymlinks(byNumber)
		if err != nil {
			continue
		}
		// The device the node belongs to, which holds its other nodes, its uevent and its subsystem link.
		dir, err := filepath.EvalSymlinks(filepath.Join(node, "device"))
		if err != nil || dir == sysDir || !strings.HasPrefix(dir, filepath.Join(sysDir, "devices")+"/") {
			dir = node
		}
		devices[dir] = true
	}
	for dir := range devices {
		if err := bind(dir, in(dir), ro); err != nil {
			return err
		}
	}
	return nil
}
