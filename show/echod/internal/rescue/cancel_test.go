//go:build linux

package rescue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// slow is a Show whose release comes from a server that sends a little and then nothing.
func slow(t *testing.T) *Actions {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(make([]byte, 20000))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	was := fetchRelease
	t.Cleanup(func() { fetchRelease = was })
	fetchRelease = func(context.Context, string) (update.Manifest, error) {
		return update.Manifest{Version: "v9.9.9", Rootfs: map[string]update.Binary{
			"arm-athena": {URL: srv.URL + "/rootfs.tar.gz", SHA256: strings.Repeat("a", 64), Size: 1000000},
		}}, nil
	}
	g := show(t, "athena")
	c := NewConnection(Nowhere{}, g, NewLog(testWriter{t}))
	return NewActions(g, c, Nowhere{}, NewLog(testWriter{t}), ReasonAsked)
}

type testWriter struct{ t *testing.T }

func (testWriter) Write(b []byte) (int, error) { return len(b), nil }

// A download can be cancelled, and nothing of the device has changed.
func TestADownloadCanBeCancelled(t *testing.T) {
	a := slow(t)
	before := firstLine(filepath.Join(a.Guard.p.Store, a.Guard.p.Screen.Set.Active))
	if err := a.Renew(KindSystem); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the first bytes", func() bool { o := a.State(); return o.Cancelable && o.Percent >= 0 })
	if err := a.Cancel(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end", func() bool { return a.State().Job == "" })
	a.mu.Lock()
	n := a.note
	a.mu.Unlock()
	if n.key != "cancelled" || n.bad {
		t.Errorf("note %+v", n)
	}
	o := a.State()
	if o.Cancelable || o.Staged != nil || firstLine(filepath.Join(a.Guard.p.Store, a.Guard.p.Screen.Set.Active)) != before {
		t.Errorf("after cancelling: %+v", o)
	}
}

// A download that brings nothing is given up after a while, and says so.
func TestAStalledDownloadEnds(t *testing.T) {
	a := slow(t)
	a.StallAfter = 200 * time.Millisecond
	if err := a.Fetch(KindSystem); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end", func() bool { return a.State().Job == "" })
	a.mu.Lock()
	n := a.note
	a.mu.Unlock()
	if n.key != "err_stalled" || !n.bad {
		t.Errorf("note %+v", n)
	}
}

// What writes is not cancelled, and the watch over a download does not touch it.
func TestWritingCannotBeCancelled(t *testing.T) {
	a := slow(t)
	a.StallAfter = 20 * time.Millisecond
	hold, writing := make(chan struct{}), make(chan context.Context, 1)
	if err := a.run("install", func(ctx context.Context) (string, error) {
		writing <- ctx
		<-hold
		return "done_system", ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	ctx := <-writing
	time.Sleep(100 * time.Millisecond)
	if o := a.State(); o.Cancelable || o.Running <= 0 {
		t.Errorf("installing: %+v", o)
	}
	if err := a.Cancel(); err == nil {
		t.Error("an installation was cancelled")
	}
	if ctx.Err() != nil {
		t.Error("its context ended")
	}
	close(hold)
	waitFor(t, "the end", func() bool { return a.State().Job == "" })
}

// Only a device with a screen gives a stalled download up by itself: the others keep to the downloader's limits.
func TestOnlyAScreenWatchesTheDownload(t *testing.T) {
	if a := slow(t); a.StallAfter != stallAfter {
		t.Errorf("a Show: %v", a.StallAfter)
	}
	g := device(t)
	if a := NewActions(g, NewConnection(Nowhere{}, g, NewLog(testWriter{t})), Nowhere{}, NewLog(testWriter{t}), ReasonAsked); a.StallAfter != 0 {
		t.Errorf("a Dot: %v", a.StallAfter)
	}
}

// A network that stops answering is said to be lost before it is given up, and a new try forgets the failure
// before it.
func TestALostNetworkIsSaid(t *testing.T) {
	home := Network{"Example Home", sampleKey(1)}
	c, a, _ := wifiDevice(t, home)
	a.add(home)
	c.JoinFor = 5 * time.Second
	start(t, c)
	waitFor(t, "the network", netIs(c, NetHome))
	if c.Status().Lost {
		t.Fatal("lost at once")
	}
	a.mu.Lock()
	a.joined = ""
	a.mu.Unlock()
	waitFor(t, "it to be said", func() bool { s := c.Status(); return s.State == NetHome && s.Lost })
	a.mu.Lock()
	a.joined = home.SSID
	a.mu.Unlock()
	waitFor(t, "it to be back", func() bool { return !c.Status().Lost })

	c.update(func(s *NetStatus) { s.Failed = "Example Home" })
	if err := c.Join(home); err != nil {
		t.Fatal(err)
	}
	if f := c.Status().Failed; f != "" {
		t.Errorf("the old failure stays: %q", f)
	}
}
