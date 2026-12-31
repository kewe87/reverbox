//go:build linux

package sandbox

import "runtime"

// filterArches are the architectures a program may call the kernel from on a device whose daemon is
// this build: a Show runs a 32-bit daemon on a 64-bit kernel, and an add-on there may bring 64-bit
// programs. Empty is an architecture there is no filter for.
func filterArches() []uint32 {
	switch runtime.GOARCH {
	case "arm", "arm64":
		return []uint32{auditARM, auditARM64}
	case "amd64":
		return []uint32{auditAMD64}
	}
	return nil
}
