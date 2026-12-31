package crashreport

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// Memory is the memory's state and the room left where dir is.
func Memory(dir string) string {
	var out []string
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			for _, k := range []string{"MemTotal:", "MemFree:", "MemAvailable:", "SwapTotal:", "SwapFree:", "Shmem:"} {
				if strings.HasPrefix(l, k) {
					out = append(out, strings.Join(strings.Fields(l), " "))
				}
			}
		}
	}
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) == nil {
		out = append(out, fmt.Sprintf("storage free: %d MB of %d MB",
			uint64(st.Bavail)*uint64(st.Bsize)>>20, uint64(st.Blocks)*uint64(st.Bsize)>>20))
	}
	return strings.Join(out, "\n")
}
