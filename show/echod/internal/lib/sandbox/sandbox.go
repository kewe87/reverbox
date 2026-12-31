// Package sandbox starts a program boxed in: in namespaces of its own, with only the files it needs,
// without capabilities it could ever get back, and with the system calls nothing on the device needs
// from it refused. The daemon (root) builds the box before it changes user, so it needs no user
// namespace, which the Show 5's kernel has none of.
//
// It is started as the daemon's own binary under the name Arg0 (cmd/internal/sandboxinit), which
// builds the box from the Config on its third descriptor and then runs the program in its place.
//
// Parts a kernel was built without are left out and named in the Report: the program still runs, and
// the daemon says so. Anything else that does not work stops the start: a program is never run with
// less than was asked of the box because something went wrong.
//
// The bind mounts that follow no link, the descriptor sweep and the way the filter is installed come
// from feature/vendorwake/sandbox, which not every edition carries.
package sandbox

// Arg0 is argv[0] of the daemon's binary when it is to build a box rather than be the daemon.
const Arg0 = "techo5-sandbox"

// Config is one boxed program. It goes to the child as JSON.
type Config struct {
	// Path and Args are the program and its arguments, as exec.Command takes them.
	Path string
	Args []string
	Dir  string
	Env  []string

	// UID, GID and Groups are who the program runs as. Never 0: the box is no box for root.
	UID, GID int
	Groups   []int

	// NProc and AddressMB are its limits, 0 for none.
	NProc     int
	AddressMB int

	// Strict is the narrow system call filter, for a program that shows pages from elsewhere: on
	// top of the refusals every program gets, only the sockets it has a use for.
	Strict bool
	// NoIPv6 refuses IPv6 sockets: for a program whose IPv6 traffic the firewall cannot hold.
	NoIPv6 bool
	// NoNetwork gives it a network of its own with nothing in it.
	NoNetwork bool

	// Root, when not nil, is the file system it sees; nil leaves it the device's own, with a /proc
	// that shows only its own processes.
	Root *Root
}

// Root is a file system of a program's own: what is named here, and nothing else.
type Root struct {
	// At is an empty folder of the host's the new root is built on. Only this program's mount
	// namespace ever sees anything there.
	At string
	// Binds are the host's files and folders in it, each at the path it has on the host.
	Binds []Bind
	// Files are files written into it, and Links symbolic links made in it, by path.
	Files map[string][]byte
	Links map[string]string
	// DRM gives it the graphics nodes of /dev/dri, with the parts of /sys its drivers read.
	DRM bool
	// TmpMB and ShmMB are the sizes of its own /tmp and /dev/shm.
	TmpMB, ShmMB int
	// MoveRoot enters the new root by moving it over the old one rather than with pivot_root, as a
	// kernel running from an initramfs has to. Set by tests; the child falls back to it by itself.
	MoveRoot bool
}

// Bind is one host file or folder inside a Root. Nothing bound can gain anything through a setuid bit.
type Bind struct {
	Path string
	// Write leaves it writable, Exec runnable.
	Write, Exec bool
	// Recursive takes the mounts inside it along.
	Recursive bool
	// Optional is left out when the host has nothing there.
	Optional bool
}

// Report is what a start had to leave out.
type Report struct {
	// Missing names the parts this kernel does not have.
	Missing []string
}

// SetupError is a box that could not be built. The program was not run.
type SetupError struct{ Reason string }

func (e *SetupError) Error() string { return "it could not be isolated: " + e.Reason }
