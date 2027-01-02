//go:build linux && reverbox

package serve

import (
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// darkRig is a home view with a compositor on its seat.
type darkRig struct {
	r      *rig
	c      *addonapi.Client
	ch     <-chan addonapi.PanelEvent
	socket string
	cli    *fakeSeatClient
}

func newDarkRig(t *testing.T, settle time.Duration) *darkRig {
	t.Helper()
	old := seatDarkSettle
	t.Cleanup(func() { seatDarkSettle = old })
	seatDarkSettle = settle

	r := newRig(t, everything)
	r.freeze()
	dev := &fakeSeatDev{}
	r.s.seatOps = dev.ops(t)
	r.s.SetScreen(&sink{})
	r.s.SetPanel(&fakePanel{})
	uid := uint32(os.Getuid())
	r.mu.Lock()
	r.peer = func(net.Conn) (uint32, error) { return uid, nil }
	r.mu.Unlock()
	d := &darkRig{r: r, c: r.dial()}
	d.ch = d.c.WatchPanel()
	r.s.SetPanelHome("meals")
	d.take(t)
	return d
}

// take has the view offered the panel, take it, start its compositor on a lit screen and draw its page.
func (d *darkRig) take(t *testing.T) {
	t.Helper()
	if !d.r.s.OfferPanel("meals", false) {
		t.Fatal("no offer")
	}
	nextPanel(t, d.ch)
	lease, err := d.c.PanelTake(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	nextPanel(t, d.ch)
	d.socket = lease.SeatSocket
	d.cli = d.compositor(t)
	d.want(t, seatServerEnableSeat)
	d.open(t)
	if err := d.c.PanelDrawn(ctx(t)); err != nil {
		t.Fatal(err)
	}
}

// compositor connects to the seat and opens it.
func (d *darkRig) compositor(t *testing.T) *fakeSeatClient {
	t.Helper()
	uc, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: d.socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = uc.Close() })
	d.cli = &fakeSeatClient{t: t, conn: uc}
	d.cli.send(seatClientOpenSeat, nil)
	d.want(t, seatServerSeatOpened)
	return d.cli
}

func (d *darkRig) want(t *testing.T, op uint16) {
	t.Helper()
	got, _, fds := d.cli.readMsg()
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
	if got != op {
		t.Fatalf("the seat said %#x, want %#x", got, op)
	}
}

func (d *darkRig) open(t *testing.T) {
	t.Helper()
	d.cli.sendOpenDevice("/dev/dri/card0")
	d.want(t, seatServerDeviceOpened)
}

// quiet fails if the seat says anything more for a while.
func (d *darkRig) quiet(t *testing.T, how time.Duration) {
	t.Helper()
	_ = d.cli.conn.SetReadDeadline(time.Now().Add(how))
	var b [4]byte
	if n, err := d.cli.conn.Read(b[:]); err == nil {
		t.Fatalf("the seat said %x, want nothing", b[:n])
	}
}

// stopped answers the seat's request to stop.
func (d *darkRig) stopped(t *testing.T) {
	t.Helper()
	d.want(t, seatServerDisableSeat)
	d.cli.send(seatClientDisableSeat, nil)
	d.want(t, seatServerSeatDisabled)
}

func (d *darkRig) screen(t *testing.T, out bool) {
	t.Helper()
	res := make(chan bool, 1)
	go func() { res <- d.r.s.PausePanel("meals", out) }()
	if out {
		d.stopped(t)
	} else {
		d.want(t, seatServerEnableSeat)
	}
	if !<-res {
		t.Fatalf("PausePanel(%v) = false", out)
	}
}

// ends has the compositor go away and waits until the seat is free again.
func (d *darkRig) ends(t *testing.T) {
	t.Helper()
	_ = d.cli.conn.Close()
	d.r.s.mu.Lock()
	seat := d.r.s.addons["meals"].panel.seat
	d.r.s.mu.Unlock()
	eventually(t, "the seat free", func() bool {
		seat.mu.Lock()
		defer seat.mu.Unlock()
		return seat.client == nil
	})
}

// A compositor started while the screen is out comes up as on a lit one, is stopped once it has
// settled, and goes on when the screen is lit.
func TestDarkScreenLetsANewCompositorIn(t *testing.T) {
	d := newDarkRig(t, 150*time.Millisecond)
	d.screen(t, true)
	d.ends(t)
	d.compositor(t)
	d.want(t, seatServerEnableSeat)
	d.open(t)
	d.stopped(t)
	if !d.r.s.PanelDark("meals") {
		t.Fatal("the panel is not held dark")
	}
	d.screen(t, false)
	if d.r.s.PanelDark("meals") {
		t.Fatal("still held dark on a lit screen")
	}
}

// Lit before it has settled, the new compositor is left alone.
func TestScreenLitBeforeTheNewCompositorSettles(t *testing.T) {
	d := newDarkRig(t, 300*time.Millisecond)
	d.screen(t, true)
	d.ends(t)
	d.compositor(t)
	d.want(t, seatServerEnableSeat)
	if !d.r.s.PausePanel("meals", false) {
		t.Fatal("PausePanel(false) = false")
	}
	d.quiet(t, 700*time.Millisecond)
}

// A seat stopped for something else than a dark screen, as for video over the panel, stays stopped.
func TestOnlyADarkScreenLetsACompositorIn(t *testing.T) {
	d := newDarkRig(t, time.Hour)
	d.r.s.mu.Lock()
	seat := d.r.s.addons["meals"].panel.seat
	d.r.s.mu.Unlock()
	res := make(chan error, 1)
	go func() { res <- seat.Disable(time.Second) }()
	d.stopped(t)
	if err := <-res; err != nil {
		t.Fatal(err)
	}
	d.ends(t)
	d.compositor(t)
	d.quiet(t, 300*time.Millisecond)
}

// What ends while the screen is out is not held against the view; on a lit screen it is.
func TestWhatEndsOnADarkScreenIsNoFailure(t *testing.T) {
	ends := map[string]func(t *testing.T, d *darkRig){
		"stalled":   func(_ *testing.T, d *darkRig) { d.r.s.ReleasePanel("meals", addonapi.PanelReasonStalled) },
		"given up":  func(_ *testing.T, d *darkRig) { d.r.s.ReleasePanel("meals", addonapi.PanelReasonAddon) },
		"went away": func(_ *testing.T, d *darkRig) { _ = d.c.Close() },
	}
	for name, end := range ends {
		for _, dark := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " dark", false: " lit"}[dark], func(t *testing.T) {
				d := newDarkRig(t, time.Hour)
				if dark {
					d.screen(t, true)
				}
				end(t, d)
				eventually(t, "the panel given back", func() bool { return d.r.s.PanelOwner() == "" && !d.r.s.PanelReleasing() })
				d.r.s.mu.Lock()
				defer d.r.s.mu.Unlock()
				fails := d.r.s.addons["meals"].home.fails
				if dark && (fails != 0 || d.r.s.homeLeft) {
					t.Errorf("dark: %d failures, left %v; want none", fails, d.r.s.homeLeft)
				}
				if !dark && fails != 1 {
					t.Errorf("lit: %d failures, want 1", fails)
				}
			})
		}
	}
}
