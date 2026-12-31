package web

import (
	"net/http"
	"testing"
)

// Saved on with no VPN program in the image, the setup page stays closed to the home network; the
// rest of the port, and the device itself, are as before.
func TestTailnetOnlyWithoutVPNStaysClosed(t *testing.T) {
	tailnetOnlyEnv(t, true, false)
	was := VPNMissing
	t.Cleanup(func() { VPNMissing = was })
	h := tailnetGate(teapot)
	for _, c := range []struct {
		missing    bool
		from, path string
		want       int
	}{
		{false, "192.0.2.7:5000", "/setup", http.StatusTeapot}, // the VPN only waits: the page is open
		{true, "192.0.2.7:5000", "/setup", http.StatusNotFound},
		{true, "192.0.2.7:5000", "/setup/save", http.StatusNotFound},
		{true, "192.0.2.7:5000", "/screenshot", http.StatusTeapot},
		{true, "127.0.0.1:5000", "/setup", http.StatusTeapot},
	} {
		VPNMissing = func() bool { return c.missing }
		if got := gateCode(h, c.from, "192.0.2.2:80", "192.0.2.2", c.path); got != c.want {
			t.Errorf("no VPN %v, %s %s: %d, want %d", c.missing, c.from, c.path, got, c.want)
		}
	}
}
