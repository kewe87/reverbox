//go:build linux

package serve

import "testing"

// PausePanel has the compositor on a panel's seat stop and go on, and says when it cannot: no panel, or
// no compositor there.
func TestPausePanelDisablesTheSeat(t *testing.T) {
	srvConn, cliConn := newUnixSocketpair(t)
	t.Cleanup(func() { _ = cliConn.Close() })
	dev := &fakeSeatDev{}
	ss := newSeatServerFromConn("/dev/dri/card0", srvConn, dev.ops(t))
	t.Cleanup(ss.Close)
	cli := &fakeSeatClient{t: t, conn: cliConn}

	a := &addon{}
	s := &Server{addons: map[string]*addon{"wall": a}}
	if s.PausePanel("wall", true) || s.PausePanel("nobody", true) {
		t.Fatal("paused an add-on without the panel")
	}
	a.panel.active, a.panel.seat = true, ss
	if s.PausePanel("wall", true) {
		t.Fatal("paused with no compositor on the seat")
	}

	cli.send(seatClientOpenSeat, nil)
	cli.readMsg() // seat_opened
	cli.readMsg() // enable_seat

	done := make(chan bool, 1)
	go func() { done <- s.PausePanel("wall", true) }()
	if op, _, _ := cli.readMsg(); op != seatServerDisableSeat {
		t.Fatalf("pause sent %#x", op)
	}
	cli.send(seatClientDisableSeat, nil)
	cli.readMsg() // seat_disabled
	if !<-done {
		t.Fatal("not paused")
	}
	if !s.PausePanel("wall", false) {
		t.Fatal("not woken")
	}
	if op, _, _ := cli.readMsg(); op != seatServerEnableSeat {
		t.Fatalf("waking sent %#x", op)
	}
}
