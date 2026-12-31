package sandbox

import (
	"fmt"
	"slices"
)

// The system call filter is a list of refusals, not of allowances: a browser's engine uses a large and
// changing set of calls, and what keeps it in is that it has no capability, no file it was not given
// and no way to a namespace of its own. The filter closes the kernel's doors it has no use for.

// Refused in every box, with "operation not permitted".
var refused = []string{
	// The file system's shape.
	"mount", "umount2", "pivot_root", "chroot", "open_tree", "move_mount", "fsopen", "fsconfig", "fsmount",
	"fspick", "mount_setattr", "open_by_handle_at", "name_to_handle_at",
	// Other processes.
	"setns", "ptrace", "process_vm_readv", "process_vm_writev", "kcmp", "pidfd_getfd",
	// The kernel itself.
	"init_module", "finit_module", "delete_module", "kexec_load", "kexec_file_load", "reboot", "swapon",
	"swapoff", "bpf", "perf_event_open", "keyctl", "add_key", "request_key", "userfaultfd", "syslog",
	"nfsservctl", "lookup_dcookie", "fanotify_init", "acct", "quotactl", "vhangup", "iopl", "ioperm",
	"mbind", "set_mempolicy", "migrate_pages", "move_pages",
	// The clock and the device's name.
	"settimeofday", "adjtimex", "clock_settime", "clock_settime64", "clock_adjtime", "clock_adjtime64",
	"sethostname", "setdomainname",
}

// Refused with "no such call", so a library falls back to the older way instead of giving up: clone3
// hides its flags from a filter behind a pointer, and io_uring does its work where no filter looks.
var absent = []string{"clone3", "io_uring_setup", "io_uring_enter", "io_uring_register"}

// filterSpec is what one filter does beyond the lists above.
type filterSpec struct {
	strict bool // only the sockets and terminal calls a browser has a use for
	noIPv6 bool
	// arches are the audit architectures a process under it may call from; any other is killed.
	arches []uint32
}

// instruction is one classic BPF instruction, as unix.SockFilter holds it.
type instruction struct {
	Code   uint16
	Jt, Jf uint8
	K      uint32
}

// BPF opcodes, linux/filter.h.
const (
	opLoad = 0x20 // BPF_LD | BPF_W | BPF_ABS
	opAnd  = 0x54 // BPF_ALU | BPF_AND | BPF_K
	opJA   = 0x05 // BPF_JMP | BPF_JA
	opJEQ  = 0x15 // BPF_JMP | BPF_JEQ | BPF_K
	opJGE  = 0x35 // BPF_JMP | BPF_JGE | BPF_K
	opJSET = 0x45 // BPF_JMP | BPF_JSET | BPF_K
	opRet  = 0x06 // BPF_RET | BPF_K
)

// Offsets in struct seccomp_data; the arguments' low halves, which is where an int is on these
// little-endian machines.
const (
	offNr   = 0
	offArch = 4
	offArg0 = 16
	offArg1 = 24
	offArg2 = 32
)

// Return values, linux/seccomp.h; the refusals carry the error the call returns.
const (
	retKill  uint32 = 0x00000000
	retErrno uint32 = 0x00050000
	retAllow uint32 = 0x7fff0000

	errPERM        = 1
	errNOSYS       = 38
	errAFNOSUPPORT = 97
)

const (
	refuse      = retErrno | errPERM
	noSuchCall  = retErrno | errNOSYS
	noSuchSort  = retErrno | errAFNOSUPPORT
	cloneNewAll = 0x7e020000 // every CLONE_NEW* flag clone and unshare take

	tiocSTI   = 0x5412 // puts input into a terminal as if typed
	tiocLINUX = 0x541c

	afUnix, afInet, afInet6, afNetlink = 1, 2, 10, 16
	sockRaw, sockPacket                = 3, 10
	netlinkRoute, netlinkUevent        = 0, 15

	x32Bit = 0x40000000
)

// asm builds a program with named jump targets. Every block ends by returning, so a jump only ever
// goes forward and within its block, well inside the eight bits a conditional jump has.
type asm struct {
	code   []instruction
	labels map[string]int
	jumps  []jump
}

type jump struct {
	at     int
	yes    string // where a match goes, "" for the next instruction
	no     string
	always bool
}

func (a *asm) emit(code uint16, k uint32) { a.code = append(a.code, instruction{Code: code, K: k}) }
func (a *asm) load(off uint32)            { a.emit(opLoad, off) }
func (a *asm) ret(v uint32)               { a.emit(opRet, v) }
func (a *asm) label(name string)          { a.labels[name] = len(a.code) }
func (a *asm) on(op uint16, k uint32, yes, no string) {
	a.jumps = append(a.jumps, jump{at: len(a.code), yes: yes, no: no})
	a.emit(op, k)
}
func (a *asm) goTo(name string) {
	a.jumps = append(a.jumps, jump{at: len(a.code), yes: name, always: true})
	a.emit(opJA, 0)
}

func (a *asm) resolve() []instruction {
	to := func(from int, name string) int {
		if name == "" {
			return 0
		}
		at, ok := a.labels[name]
		if !ok || at <= from {
			panic(fmt.Sprintf("sandbox: the filter jumps from %d to %q, which is not ahead", from, name))
		}
		return at - from - 1
	}
	for _, j := range a.jumps {
		if j.always {
			a.code[j.at].K = uint32(to(j.at, j.yes))
			continue
		}
		yes, no := to(j.at, j.yes), to(j.at, j.no)
		if yes > 255 || no > 255 {
			panic("sandbox: a conditional jump of the filter is too long")
		}
		a.code[j.at].Jt, a.code[j.at].Jf = uint8(yes), uint8(no)
	}
	return a.code
}

// build makes the program for s.
func build(s filterSpec) []instruction {
	a := &asm{labels: map[string]int{}}
	a.load(offArch)
	for i, arch := range s.arches {
		next := fmt.Sprintf("arch%d", i+1)
		a.on(opJEQ, arch, "", next)
		a.goTo(fmt.Sprintf("section%d", i))
		a.label(next)
	}
	a.ret(retKill)
	for i, arch := range s.arches {
		a.label(fmt.Sprintf("section%d", i))
		section(a, s, arch, fmt.Sprintf("a%d.", i))
	}
	return a.resolve()
}

// section is the checks for one architecture's numbers.
func section(a *asm, s filterSpec, arch uint32, p string) {
	a.load(offNr)
	if arch == auditAMD64 {
		// The x32 calls have numbers of their own under the same architecture.
		a.on(opJGE, x32Bit, "", p+"x32")
		a.ret(refuse)
		a.label(p + "x32")
	}
	n := 0
	// block is one call's check: what follows the match ends in a return on every way.
	block := func(name string, body func(p string)) {
		nr := numbers[name].on(arch)
		if nr == none {
			return
		}
		n++
		next := fmt.Sprintf("%sn%d", p, n)
		a.on(opJEQ, uint32(nr), "", next)
		body(next + ".")
		a.label(next)
	}
	for _, name := range refused {
		block(name, func(string) { a.ret(refuse) })
	}
	for _, name := range absent {
		block(name, func(string) { a.ret(noSuchCall) })
	}
	// A new namespace, by either of the calls that can ask for one.
	for _, name := range []string{"clone", "unshare"} {
		block(name, func(p string) {
			a.load(offArg0)
			a.on(opJSET, cloneNewAll, "", p+"ok")
			a.ret(refuse)
			a.label(p + "ok")
			a.ret(retAllow)
		})
	}
	block("ioctl", func(p string) {
		a.load(offArg1)
		a.on(opJEQ, tiocSTI, p+"no", "")
		a.on(opJEQ, tiocLINUX, p+"no", "")
		a.ret(retAllow)
		a.label(p + "no")
		a.ret(refuse)
	})
	if s.strict || s.noIPv6 {
		block("socket", func(p string) { sockets(a, s, p) })
	}
	if s.strict {
		block("personality", func(p string) {
			a.load(offArg0)
			// The query, Linux and 32-bit Linux, with and without the flag a 32-bit kernel sets itself.
			for _, v := range []uint32{0xffffffff, 0, 0x0008, 0x00800000, 0x00800008} {
				a.on(opJEQ, v, p+"ok", "")
			}
			a.ret(refuse)
			a.label(p + "ok")
			a.ret(retAllow)
		})
	}
	a.ret(retAllow)
}

// sockets is which sockets may be made: in the strict filter only the local ones, the internet's
// without raw ones, and the two netlink families a resolver and the display's hotplug watch use.
func sockets(a *asm, s filterSpec, p string) {
	a.load(offArg0)
	if s.noIPv6 {
		a.on(opJEQ, afInet6, p+"sort", "")
	}
	if !s.strict {
		a.ret(retAllow)
		a.label(p + "sort")
		a.ret(noSuchSort)
		return
	}
	a.on(opJEQ, afUnix, p+"ok", "")
	a.on(opJEQ, afInet, p+"type", "")
	a.on(opJEQ, afInet6, p+"type", "")
	a.on(opJEQ, afNetlink, p+"netlink", "")
	a.label(p + "sort")
	a.ret(noSuchSort)
	a.label(p + "netlink")
	a.load(offArg2)
	a.on(opJEQ, netlinkRoute, p+"ok", "")
	a.on(opJEQ, netlinkUevent, p+"ok", "")
	a.ret(refuse)
	a.label(p + "type")
	a.load(offArg1)
	a.emit(opAnd, 0xf) // without SOCK_NONBLOCK and SOCK_CLOEXEC
	a.on(opJEQ, sockRaw, p+"raw", "")
	a.on(opJEQ, sockPacket, p+"raw", "")
	a.label(p + "ok")
	a.ret(retAllow)
	a.label(p + "raw")
	a.ret(refuse)
}

// knownNames is every call the lists name, for the test that holds them to numbers.
func knownNames() []string {
	return slices.Concat(refused, absent, []string{"clone", "unshare", "ioctl", "socket", "personality"})
}
