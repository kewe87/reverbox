//go:build linux

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// eviocgkey is EVIOCGKEY(keyBytes): which keys of an input device are down.
const eviocgkey = 2<<30 | keyBytes<<16 | 'E'<<8 | 0x18

// keyState is a variable for the tests, which have no input devices.
var keyState = func(dev string) (bits [keyBytes]byte, err error) {
	f, err := os.Open(dev)
	if err != nil {
		return bits, err
	}
	defer f.Close()
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgkey, uintptr(unsafe.Pointer(&bits[0]))); e != 0 {
		return bits, e
	}
	return bits, nil
}
