//go:build linux

package sandbox

import "testing"

// checkNumbers holds the table to the numbers x/sys/unix has for one architecture, both ways.
func checkNumbers(t *testing.T, arch uint32, want map[string]int) {
	t.Helper()
	for name, n := range numbers {
		got := n.on(arch)
		w, ok := want[name]
		switch {
		case !ok && got != none:
			t.Errorf("%s: the table says %d, and this architecture has no such call here", name, got)
		case ok && got != w:
			t.Errorf("%s: the table says %d, the kernel %d", name, got, w)
		}
	}
	for name := range want {
		if _, ok := numbers[name]; !ok {
			t.Errorf("%s is not in the table", name)
		}
	}
}
