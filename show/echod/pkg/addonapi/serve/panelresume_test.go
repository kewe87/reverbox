//go:build linux

package serve

import (
	"net"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// resumeRig is "meals", opened by hand, with the panel taken to come back and a compositor on its seat.
type resumeRig struct {
	r      *rig
	p      *fakePanel
	c      *addonapi.Client
	ch     <-chan addonapi.PanelEvent
	socket string
	cli    *fakeSeatClient
}

func newResumeRig(t *testing.T) *resumeRig {
	t.Helper()
	return newSeatRig(t, true)
}

// newSeatRig is newResumeRig, asking for the panel to come back or not.
func newSeatRig(t *testing.T, resume bool) *resumeRig {
	t.Helper()
	r := newRig(t, everything)
	r.freeze()
	dev := &fakeSeatDev{}
	r.s.seatOps = dev.ops(t)
	p := &fakePanel{}
	r.s.SetScreen(&sink{})
	r.s.SetPanel(p)
	uid := uint32(os.Getuid())
	r.mu.Lock()
	r.peer = func(net.Conn) (uint32, error) { return uid, nil }
	r.mu.Unlock()
	rr := &resumeRig{r: r, p: p, c: r.dial()}
	rr.ch = rr.c.WatchPanel()
	r.s.Asked("meals")
	take := rr.c.PanelTakeResumable
	if !resume {
		take = rr.c.PanelTake
	}
	lease, err := take(ctx(t))
	if err != nil {
		t.Fatalf("panel.take: %v", err)
	}
	if ev := nextPanel(t, rr.ch); !ev.State.Active {
		t.Fatalf("%+v", ev)
	}
	rr.socket = lease.SeatSocket
	uc, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: rr.socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = uc.Close() })
	rr.cli = &fakeSeatClient{t: t, conn: uc}
	rr.cli.send(seatClientOpenSeat, nil)
	rr.want(t, seatServerSeatOpened)
	rr.want(t, seatServerEnableSeat)
	rr.cli.sendOpenDevice("/dev/dri/card0")
	rr.want(t, seatServerDeviceOpened)
	return rr
}

func (rr *resumeRig) want(t *testing.T, op uint16) {
	t.Helper()
	got, _, fds := rr.cli.readMsg()
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
	if got != op {
		t.Fatalf("the seat said %#x, want %#x", got, op)
	}
}

// cover has the device take the panel back for why, the compositor answering its stop.
func (rr *resumeRig) cover(t *testing.T, why string) addonapi.PanelState {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		rr.r.s.ReleasePanel("meals", why)
	}()
	if comesBack(why) {
		rr.want(t, seatServerDisableSeat)
		rr.cli.send(seatClientDisableSeat, nil)
		rr.want(t, seatServerSeatDisabled)
	}
	<-done
	ev := nextPanel(t, rr.ch)
	if ev.State.Active || ev.State.Reason != why {
		t.Fatalf("%s: %+v", why, ev)
	}
	return ev.State
}

// comeBack offers the panel and takes it: the same seat, its compositor woken.
func (rr *resumeRig) comeBack(t *testing.T) {
	t.Helper()
	if !rr.r.s.OfferResume("meals") {
		t.Fatal("no offer")
	}
	if ev := nextPanel(t, rr.ch); ev.Event != addonapi.EventPanelOffer {
		t.Fatalf("%+v, not the offer", ev)
	}
	got := make(chan addonapi.PanelLease, 1)
	go func() {
		lease, err := rr.c.PanelTakeResumable(ctx(t))
		if err != nil {
			t.Error(err)
		}
		got <- lease
	}()
	rr.want(t, seatServerEnableSeat)
	if lease := <-got; lease.SeatSocket != rr.socket {
		t.Fatalf("a seat socket %q, want the one before", lease.SeatSocket)
	}
	if ev := nextPanel(t, rr.ch); !ev.State.Active {
		t.Fatalf("%+v", ev)
	}
}

// gone is the seat having been let go: its compositor is hung up on, and its socket is not there.
func (rr *resumeRig) gone(t *testing.T) {
	t.Helper()
	eventually(t, "the seat let go", func() bool { _, err := os.Stat(rr.socket); return os.IsNotExist(err) })
	if id := rr.r.s.PanelKeptSeat(); id != "" {
		t.Errorf("%q still waits", id)
	}
	if rr.r.s.OfferResume("meals") {
		t.Error("offered a panel that is not kept")
	}
}

// A panel covered by what passes by itself is kept, offered again and taken with the same compositor;
// one take for each offer.
func TestPanelResumeAfterATurn(t *testing.T) {
	rr := newResumeRig(t)
	for _, why := range []string{addonapi.PanelReasonVoice, addonapi.PanelReasonPreempted} {
		if !rr.cover(t, why).Resume {
			t.Fatalf("%s: not kept", why)
		}
		if rr.r.s.PanelKeptSeat() != "meals" {
			t.Fatalf("%s: nothing waits", why)
		}
		if _, err := rr.c.PanelTake(ctx(t)); code(err) != addonapi.CodeBusy {
			t.Fatalf("%s: a take before the offer = %v", why, err)
		}
		rr.comeBack(t)
		if rr.r.s.OfferResume("meals") {
			t.Fatalf("%s: offered while it has the panel", why)
		}
	}
	if want := []string{"meals", "meals", "meals"}; !slices.Equal(rr.p.takes, want) {
		t.Errorf("taken %v", rr.p.takes)
	}
}

// During the turn that covers it nothing is offered.
func TestPanelResumeNotDuringATurn(t *testing.T) {
	rr := newResumeRig(t)
	rr.r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceListening})
	rr.cover(t, addonapi.PanelReasonVoice)
	if rr.r.s.OfferResume("meals") {
		t.Fatal("offered during the turn")
	}
	rr.r.s.Voice(addonapi.VoiceEvent{State: addonapi.VoiceIdle})
	rr.comeBack(t)
}

// What a person does is not undone, and neither is the night: nothing is kept.
func TestPanelResumeNotAfterAPerson(t *testing.T) {
	for _, why := range []string{addonapi.PanelReasonGesture, addonapi.PanelReasonButtons, addonapi.PanelReasonDevice, addonapi.PanelReasonNight} {
		t.Run(why, func(t *testing.T) {
			rr := newResumeRig(t)
			if rr.cover(t, why).Resume {
				t.Fatal("kept")
			}
			rr.gone(t)
		})
	}
}

// An offer nobody takes, a page kept too long, the add-on giving it up, and its connection ending each let
// the seat go.
func TestPanelResumeLetsGo(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *resumeRig){
		"an offer left unanswered": func(t *testing.T, rr *resumeRig) {
			if !rr.r.s.OfferResume("meals") {
				t.Fatal("no offer")
			}
			nextPanel(t, rr.ch)
			rr.r.advance(addonapi.PanelOfferWindow + time.Second)
			if id := rr.r.s.PanelKeptSeat(); id != "" {
				t.Errorf("%q still waits", id)
			}
		},
		"kept too long": func(t *testing.T, rr *resumeRig) {
			rr.r.advance(panelResumeFor + time.Second)
			if id := rr.r.s.PanelKeptSeat(); id != "" {
				t.Errorf("%q still waits", id)
			}
		},
		"released by the add-on": func(t *testing.T, rr *resumeRig) {
			if err := rr.c.PanelRelease(ctx(t)); err != nil {
				t.Fatal(err)
			}
		},
		"the connection ended": func(t *testing.T, rr *resumeRig) { _ = rr.c.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			rr := newResumeRig(t)
			rr.cover(t, addonapi.PanelReasonVoice)
			end(t, rr)
			rr.gone(t)
		})
	}
}

// Without asking, nothing changes: the seat ends with the panel, and its compositor is not stopped
// first, only hung up on.
func TestPanelResumeOnlyWhenAsked(t *testing.T) {
	rr := newSeatRig(t, false)
	done := make(chan struct{})
	go func() { defer close(done); rr.r.s.ReleasePanel("meals", addonapi.PanelReasonVoice) }()
	_ = rr.cli.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var b [4]byte
	if n, err := rr.cli.conn.Read(b[:]); err == nil {
		t.Fatalf("the seat said %x, want to be hung up on", b[:n])
	}
	<-done
	if ev := nextPanel(t, rr.ch); ev.State.Active || ev.State.Resume {
		t.Fatalf("%+v", ev)
	}
	rr.gone(t)
}
