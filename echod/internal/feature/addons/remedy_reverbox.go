//go:build reverbox

package addons

import (
	"os"
	"strings"
)

// kernelRelease is the running kernel's release, a test's own in tests.
var kernelRelease = func() string {
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return string(b)
}

// holdRemedy is what the card adds where the kernel cannot hold one user's traffic: on Reverbox that is
// Linux 6.1, and the way out is Linux 6.18, which the Reverbox program on a PC puts on the device.
func holdRemedy(lang string) string {
	if !strings.HasPrefix(kernelRelease(), "6.1.") {
		return ""
	}
	if lang == "de" {
		return ". Dafür braucht das Gerät Linux 6.18: Es kommt über das Reverbox-Programm am PC"
	}
	return ". This needs Linux 6.18 on the device, which comes with the Reverbox program on your PC"
}
