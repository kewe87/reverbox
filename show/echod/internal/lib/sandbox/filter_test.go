package sandbox

import (
	"fmt"
	"testing"
)

// run is what the kernel's classic BPF machine answers for one system call.
func run(t *testing.T, code []instruction, arch uint32, nr int, args ...uint32) uint32 {
	t.Helper()
	data := map[uint32]uint32{offNr: uint32(nr), offArch: arch}
	for i, v := range args {
		data[offArg0+uint32(i)*8] = v
	}
	var acc uint32
	for pc := 0; pc < len(code); pc++ {
		in := code[pc]
		jump := func(match bool) {
			if match {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		}
		switch in.Code {
		case opLoad:
			acc = data[in.K]
		case opAnd:
			acc &= in.K
		case opJA:
			pc += int(in.K)
		case opJEQ:
			jump(acc == in.K)
		case opJGE:
			jump(acc >= in.K)
		case opJSET:
			jump(acc&in.K != 0)
		case opRet:
			return in.K
		default:
			t.Fatalf("instruction %d: unknown code %#x", pc, in.Code)
		}
	}
	t.Fatal("the filter ran past its end")
	return 0
}

func verdict(v uint32) string {
	switch v {
	case retAllow:
		return "allow"
	case retKill:
		return "kill"
	case refuse:
		return "EPERM"
	case noSuchCall:
		return "ENOSYS"
	case noSuchSort:
		return "EAFNOSUPPORT"
	}
	return fmt.Sprintf("%#x", v)
}

var allArches = []uint32{auditARM, auditARM64, auditAMD64}

func TestEveryNameHasNumbers(t *testing.T) {
	for _, name := range knownNames() {
		n, ok := numbers[name]
		if !ok {
			t.Errorf("%s has no numbers", name)
			continue
		}
		if n.arm == none && n.arm64 == none && n.amd64 == none {
			t.Errorf("%s is on no architecture", name)
		}
	}
	// A number used twice would have the first check answer for the second call.
	for _, arch := range allArches {
		seen := map[int]string{}
		for name, n := range numbers {
			nr := n.on(arch)
			if nr == none {
				continue
			}
			if other, ok := seen[nr]; ok {
				t.Errorf("arch %#x: %s and %s both have number %d", arch, name, other, nr)
			}
			seen[nr] = name
		}
	}
}

func TestFilterRefusesWhatItLists(t *testing.T) {
	for _, strict := range []bool{false, true} {
		code := build(filterSpec{strict: strict, arches: allArches})
		for _, arch := range allArches {
			for _, list := range []struct {
				names []string
				want  uint32
			}{{refused, refuse}, {absent, noSuchCall}} {
				for _, name := range list.names {
					nr := numbers[name].on(arch)
					if nr == none {
						continue
					}
					if got := run(t, code, arch, nr); got != list.want {
						t.Errorf("strict=%t arch %#x %s: %s, want %s", strict, arch, name, verdict(got), verdict(list.want))
					}
				}
			}
			for name, nr := range map[string]int{"read": 0, "write_like": 4096} {
				if got := run(t, code, arch, nr); got != retAllow {
					t.Errorf("strict=%t arch %#x %s: %s, want allow", strict, arch, name, verdict(got))
				}
			}
		}
	}
}

func TestFilterArguments(t *testing.T) {
	const (
		cloneThread = 0x00010f00 // VM, FS, FILES, SIGHAND, THREAD
		cloneNewNS  = 0x00020000
		cloneNewU   = 0x10000000
		cloneNewNet = 0x40000000
		nonblock    = 0x800
		stream      = 1
		datagram    = 2
		afPacket    = 17
		afBluetooth = 31
		afAlg       = 38
		netfilter   = 12
		sigchld     = 17
	)
	strict := build(filterSpec{strict: true, arches: allArches})
	compatible := build(filterSpec{arches: allArches})
	v4only := build(filterSpec{strict: true, noIPv6: true, arches: allArches})
	v4onlyCompat := build(filterSpec{noIPv6: true, arches: allArches})
	for _, arch := range allArches {
		for _, c := range []struct {
			what string
			code []instruction
			call string
			args []uint32
			want uint32
		}{
			{"a thread", strict, "clone", []uint32{cloneThread}, retAllow},
			{"a fork", strict, "clone", []uint32{sigchld}, retAllow},
			{"a new user namespace", strict, "clone", []uint32{cloneNewU | sigchld}, refuse},
			{"a new mount namespace", compatible, "unshare", []uint32{cloneNewNS}, refuse},
			{"a new network", compatible, "clone", []uint32{cloneNewNet}, refuse},
			{"unshare of files", strict, "unshare", []uint32{0x400}, retAllow},
			{"a terminal size", strict, "ioctl", []uint32{1, 0x5413}, retAllow},
			{"a graphics ioctl", strict, "ioctl", []uint32{1, 0xc04064aa}, retAllow},
			{"typing into a terminal", strict, "ioctl", []uint32{0, tiocSTI}, refuse},
			{"the console", compatible, "ioctl", []uint32{0, tiocLINUX}, refuse},
			{"a local socket", strict, "socket", []uint32{afUnix, stream}, retAllow},
			{"a TCP socket", strict, "socket", []uint32{afInet, stream | nonblock}, retAllow},
			{"a UDP socket", strict, "socket", []uint32{afInet6, datagram}, retAllow},
			{"a raw socket", strict, "socket", []uint32{afInet, sockRaw | nonblock}, refuse},
			{"a raw IPv6 socket", strict, "socket", []uint32{afInet6, sockRaw}, refuse},
			{"an old packet socket", strict, "socket", []uint32{afInet, sockPacket}, refuse},
			{"a packet socket", strict, "socket", []uint32{afPacket, sockRaw}, noSuchSort},
			{"bluetooth", strict, "socket", []uint32{afBluetooth, stream}, noSuchSort},
			{"the crypto socket", strict, "socket", []uint32{afAlg, 5}, noSuchSort},
			{"routes", strict, "socket", []uint32{afNetlink, sockRaw, netlinkRoute}, retAllow},
			{"hotplug", strict, "socket", []uint32{afNetlink, datagram, netlinkUevent}, retAllow},
			{"netfilter", strict, "socket", []uint32{afNetlink, sockRaw, netfilter}, refuse},
			{"netfilter, compatible", compatible, "socket", []uint32{afNetlink, sockRaw, netfilter}, retAllow},
			{"a packet socket, compatible", compatible, "socket", []uint32{afPacket, sockRaw}, retAllow},
			{"IPv6 when it is shut", v4only, "socket", []uint32{afInet6, stream}, noSuchSort},
			{"IPv4 when IPv6 is shut", v4only, "socket", []uint32{afInet, stream}, retAllow},
			{"IPv6 shut, compatible", v4onlyCompat, "socket", []uint32{afInet6, stream}, noSuchSort},
			{"IPv6 shut, a local socket", v4onlyCompat, "socket", []uint32{afUnix, stream}, retAllow},
			{"the personality query", strict, "personality", []uint32{0xffffffff}, retAllow},
			{"32-bit Linux", strict, "personality", []uint32{8}, retAllow},
			{"no address randomising", strict, "personality", []uint32{0x0040000}, refuse},
			{"personality, compatible", compatible, "personality", []uint32{0x0040000}, retAllow},
		} {
			nr := numbers[c.call].on(arch)
			if got := run(t, c.code, arch, nr, c.args...); got != c.want {
				t.Errorf("arch %#x, %s: %s, want %s", arch, c.what, verdict(got), verdict(c.want))
			}
		}
	}
}

func TestFilterKillsOtherArchitectures(t *testing.T) {
	code := build(filterSpec{strict: true, arches: []uint32{auditARM, auditARM64}})
	for _, arch := range []uint32{auditAMD64, 0x40000003 /* i386 */, 0x28 /* big-endian spelling */} {
		if got := run(t, code, arch, 0); got != retKill {
			t.Errorf("arch %#x: %s, want kill", arch, verdict(got))
		}
	}
	amd := build(filterSpec{strict: true, arches: []uint32{auditAMD64}})
	if got := run(t, amd, auditAMD64, x32Bit|165); got != refuse {
		t.Errorf("an x32 call: %s, want EPERM", verdict(got))
	}
}
