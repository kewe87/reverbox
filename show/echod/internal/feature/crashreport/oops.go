package crashreport

import (
	"log/slog"
	"os"
	"path/filepath"
)

// procSys is the kernel's settings, a variable for the tests.
var procSys = "/proc/sys"

// panicSeconds is how long after a panic the kernel restarts the device.
const panicSeconds = "5"

// restartOnOops has a kernel fault restart the device in a build that asks for it (rebootOnOops): a
// kernel that carries on after an oops is a damaged one, and only a restart leaves a report of it. The
// time to the restart is set first, so that there is never a panic without one.
func restartOnOops() {
	if !rebootOnOops {
		return
	}
	for _, s := range [][2]string{{"panic", panicSeconds}, {"panic_on_oops", "1"}} {
		if err := os.WriteFile(filepath.Join(procSys, "kernel", s[0]), []byte(s[1]+"\n"), 0o644); err != nil {
			slog.Warn("crash reports: a kernel fault will not restart the device", "err", err)
			return
		}
	}
}
