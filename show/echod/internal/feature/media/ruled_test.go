package media

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/netguard"
)

// A track with a rule of its own is held to it at every connection, after a redirect too.
func TestARuleHoldsAfterARedirect(t *testing.T) {
	refused := netguard.Refused
	netguard.Refused = func(net.IP) bool { return false } // the test's servers are on loopback
	t.Cleanup(func() { netguard.Refused = refused })
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached.Add(1) }))
	t.Cleanup(other.Close)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/?d=secret", http.StatusFound)
	}))
	t.Cleanup(first.Close)
	allowed := netip.MustParseAddrPort(first.Listener.Addr().String()).Port()
	rule := netguard.Rule(func(_ string, _ netip.Addr, port int) error {
		if port != int(allowed) {
			return errors.New("not declared")
		}
		return nil
	})

	s := liveStream(t)
	waitDone(t, s.play(first.URL+"/a.mp3", false, &Title{Addon: true, Rule: &rule}, true))
	if n := reached.Load(); n != 0 {
		t.Fatalf("the redirect was followed past the rule: %d requests", n)
	}
	// Without a rule the same redirect is followed, as ever.
	waitDone(t, s.play(first.URL+"/a.mp3", false, &Title{Addon: true}, true))
	if reached.Load() == 0 {
		t.Error("the redirect was not followed without a rule")
	}
}
