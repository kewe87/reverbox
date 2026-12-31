package crashreport

import (
	"os"
	"path/filepath"
	"testing"
)

// kernelSettings is a /proc/sys of a Show's kernel as it boots without a panic= of its own.
func kernelSettings(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "kernel"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"panic", "panic_on_oops"} {
		if err := os.WriteFile(filepath.Join(dir, "kernel", name), []byte("0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func wantSettings(t *testing.T, dir string) {
	t.Helper()
	want := map[string]string{"panic": "0\n", "panic_on_oops": "0\n"}
	if wantRestart {
		want = map[string]string{"panic": "5\n", "panic_on_oops": "1\n"}
	}
	for name, v := range want {
		if b, _ := os.ReadFile(filepath.Join(dir, "kernel", name)); string(b) != v {
			t.Errorf("kernel.%s is %q, want %q", name, b, v)
		}
	}
}

// A Reverbox Show has a kernel fault restart it after five seconds; other builds leave the kernel alone.
func TestRestartOnOops(t *testing.T) {
	dir := t.TempDir()
	kernelSettings(t, dir)
	old := procSys
	t.Cleanup(func() { procSys = old })
	procSys = dir
	restartOnOops()
	wantSettings(t, dir)
}
