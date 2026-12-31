//go:build linux

package rescue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// later moves a clock on and gives whoever watches it a few looks.
func later(c *clock, d time.Duration) {
	c.pass(d)
	time.Sleep(40 * time.Millisecond)
}

func restarts(a *air) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.restarts
}

// goingBack is a device that came because it had no Wi-Fi, after returns in a row that did not help, with a
// network it knows that is not there yet.
func goingBack(t *testing.T, returns string) (*Server, *air, Network, *clock) {
	t.Helper()
	home := Network{"Example Home", sampleKey(1)}
	c, a, _ := wifiDevice(t, home)
	if returns != "" {
		put(t, filepath.Join(c.Guard.p.Data, dataReturns), []byte(returns))
	}
	setWords(t, c.Guard.p, returnAsked, whyNoWiFi)
	s := NewServer(c.Guard, c, a, c.Log, Why(c.Guard.p))
	if s.Reason != ReasonNoWiFi {
		t.Fatalf("reason %q", s.Reason)
	}
	s.Linger = 0
	at := &clock{}
	s.now = at.now
	return s, a, home, at
}

// back runs the watch for the way back.
func back(t *testing.T, s *Server) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.goBack(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

// atNetwork has the connection say that it is on the known network, without running it.
func atNetwork(s *Server, home Network, given bool) {
	s.Conn.update(func(n *NetStatus) { n.State, n.SSID, n.Given = NetHome, home.SSID, given })
	time.Sleep(40 * time.Millisecond)
}

func bothGood(t *testing.T, p Paths) {
	t.Helper()
	slots, err := Slots(p)
	if err != nil || len(slots) != 2 || slots[0].State != "good" || slots[1].State != "good" {
		t.Errorf("slots %+v, %v", slots, err)
	}
}

// A router that was off and is back: the device's own network gives way, and the device goes back to TECHO5
// by itself, with both systems as they were.
func TestGoesBackWhenTheRouterDoes(t *testing.T) {
	s, a, home, at := goingBack(t, "")
	put(t, filepath.Join(s.Guard.p.Store, "slots/b.state"), []byte("good\n"))
	bothGood(t, s.Guard.p)
	start(t, s.Conn)
	back(t, s)
	waitFor(t, "the device's own network", netIs(s.Conn, NetAP))
	later(at, 3*time.Hour)
	if restarts(a) != 0 {
		t.Fatal("it went back without a network")
	}
	a.add(home)
	waitFor(t, "the known network", netIs(s.Conn, NetHome))
	time.Sleep(40 * time.Millisecond)
	later(at, settleFor-time.Second)
	if restarts(a) != 0 {
		t.Fatal("it did not wait for the network to hold")
	}
	later(at, 2*time.Second)
	waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
	if got := returnCount(s.Guard.p); got != 1 {
		t.Errorf("%d returns counted", got)
	}
	if m := readMisc(t, s.Guard.p); m != (Misc{Message: messageBoot}) {
		t.Errorf("misc = %+v", m)
	}
	bothGood(t, s.Guard.p)
}

// Each return that did not help makes it wait longer, up to an hour and not beyond.
func TestReturnPauses(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 0, 1: 5 * time.Minute, 2: 10 * time.Minute, 3: 20 * time.Minute, 4: 40 * time.Minute, 5: time.Hour, 6: time.Hour, 1000: time.Hour} {
		if got := returnPause(n); got != want {
			t.Errorf("after %d: %v, want %v", n, got, want)
		}
	}
	s, a, home, at := goingBack(t, "2\n")
	back(t, s)
	time.Sleep(40 * time.Millisecond)
	atNetwork(s, home, false)
	later(at, returnPause(2)-time.Second)
	if restarts(a) != 0 {
		t.Fatal("it did not wait")
	}
	later(at, 2*time.Second)
	waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
	if got := returnCount(s.Guard.p); got != 3 {
		t.Errorf("%d returns counted", got)
	}
}

// A network somebody just gave is a new chance: no pause, and the browser that gave it does not keep it here.
func TestGoesBackAtOnceWithAGivenNetwork(t *testing.T) {
	s, a, home, at := goingBack(t, "5\n")
	s.sessions["one"] = &session{until: at.now().Add(approvedFor)}
	back(t, s)
	time.Sleep(40 * time.Millisecond)
	atNetwork(s, home, true)
	later(at, settleFor+time.Second)
	waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
	if got := returnCount(s.Guard.p); got != 1 {
		t.Errorf("%d returns counted", got)
	}
}

// It does not go while somebody is at the page or something is running.
func TestDoesNotGoWhileInUse(t *testing.T) {
	s, a, home, at := goingBack(t, "")
	s.smu.Lock()
	s.sessions["one"] = &session{until: at.now().Add(approvedFor)}
	s.smu.Unlock()
	back(t, s)
	atNetwork(s, home, false)
	later(at, settleFor+time.Minute)
	if restarts(a) != 0 {
		t.Fatal("it went from under an approved browser")
	}
	if !s.begin("upload") {
		t.Fatal("busy")
	}
	later(at, approvedFor)
	if restarts(a) != 0 {
		t.Fatal("it went during an upload")
	}
	s.end("", nil)
	waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
}

// A network that was given and could not be kept is not one TECHO5 would be on: it stays.
func TestStaysWhenTheGivenNetworkCouldNotBeKept(t *testing.T) {
	s, a, home, at := goingBack(t, "")
	s.Conn.update(func(n *NetStatus) { n.Unsaved = true })
	back(t, s)
	atNetwork(s, home, true)
	later(at, 3*time.Hour)
	if restarts(a) != 0 {
		t.Error("it went back on a network it did not keep")
	}
}

// Without a count nothing would make the pauses grow, so it waits the longest of them from the start.
func TestWaitsTheLongestWithoutACount(t *testing.T) {
	s, a, home, at := goingBack(t, "")
	if err := os.MkdirAll(filepath.Join(s.Guard.p.Data, dataReturns), 0o700); err != nil {
		t.Fatal(err)
	}
	back(t, s)
	atNetwork(s, home, false)
	later(at, longestPause-time.Minute)
	if restarts(a) != 0 {
		t.Fatal("it did not wait")
	}
	later(at, 2*time.Minute)
	waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
}

// Only a rescue system that came for want of Wi-Fi goes back for one; one asked for by hand, or one that came
// after failed starts, stays.
func TestOnlyNoWiFiGoesBack(t *testing.T) {
	for _, why := range []Reason{ReasonNoWiFi, ReasonAsked, ReasonTries} {
		t.Run(string(why), func(t *testing.T) {
			home := Network{"Example Home", sampleKey(1)}
			c, a, _ := wifiDevice(t, home)
			a.add(home)
			s := NewServer(c.Guard, c, a, c.Log, why)
			s.Linger = 0
			at := &clock{}
			s.now = at.now
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error)
			go func() { done <- s.Serve(ctx, "127.0.0.1:0") }()
			waitFor(t, "the known network", netIs(c, NetHome))
			time.Sleep(40 * time.Millisecond)
			later(at, 24*time.Hour)
			later(at, 24*time.Hour)
			if why == ReasonNoWiFi {
				waitFor(t, "the restart", func() bool { return restarts(a) == 1 })
			} else if restarts(a) != 0 {
				t.Error("it went back by itself")
			}
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

// What a count that is nonsense, or none, stands for.
func TestReturnCount(t *testing.T) {
	g := device(t)
	for content, want := range map[string]int{"": 0, "3\n": 3, "-2": 0, "many": 0} {
		put(t, filepath.Join(g.p.Data, dataReturns), []byte(content))
		if got := returnCount(g.p); got != want {
			t.Errorf("%q: %d", content, got)
		}
	}
	if err := g.PutReturnCount(7); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(g.p.Data, dataReturns)); err != nil || string(b) != "7\n" {
		t.Errorf("written %q, %v", b, err)
	}
}
