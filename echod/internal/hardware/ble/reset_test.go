//go:build linux

package ble

import (
	"bytes"
	"testing"
	"time"
)

// quickRetake shortens the wait before the scan is taken back, for this test.
func quickRetake(t *testing.T) {
	t.Helper()
	was := retakeAfter
	retakeAfter = 20 * time.Millisecond
	t.Cleanup(func() { retakeAfter = was })
}

// feed hands the reader a packet as it arrives from the socket.
func feed(t *testing.T, r *Radio, pkt []byte) {
	t.Helper()
	if _, err := r.parse(pkt, func(Advertisement) {}); err != nil {
		t.Fatal(err)
	}
}

// The kernel powering hci0 on resets the controller, and the scan is gone with that.
func TestTheScanComesBackAfterAReset(t *testing.T) {
	for _, scanning := range []bool{true, false} {
		quickRetake(t)
		r, peer := pausedRadio(t, scanning)

		feed(t, r, packet(cmdReset, nil))
		if got := written(peer); len(got) != 0 {
			t.Fatalf("scanning %v: a reset wrote %x at once", scanning, got)
		}
		time.Sleep(80 * time.Millisecond)
		var want [][]byte
		if scanning {
			want = [][]byte{
				packet(cmdLEScanEnable, []byte{0x00, 0x00}),
				packet(cmdLEScanParams, scanParams(true)),
				packet(cmdLEScanEnable, []byte{0x01, 0x00}),
			}
		}
		got := written(peer)
		if len(got) != len(want) {
			t.Fatalf("scanning %v: after a reset wrote %x, want %x", scanning, got, want)
		}
		for i := range want {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("command %d after a reset = %x, want %x", i, got[i], want[i])
			}
		}
	}
}

// Until its power-on is through hci0 takes no command: the scan is asked for again, and not forever.
func TestTheScanIsAskedForAgainWhileTheControllerIsDown(t *testing.T) {
	quickRetake(t)
	r, peer := pausedRadio(t, true)
	up := r.fd
	r.mu.Lock()
	r.fd = -1
	r.mu.Unlock()

	feed(t, r, packet(cmdReset, nil))
	time.Sleep(70 * time.Millisecond)
	r.mu.Lock()
	r.fd = up
	r.mu.Unlock()
	time.Sleep(80 * time.Millisecond)
	if got := written(peer); len(got) != 3 {
		t.Fatalf("once the controller was up: wrote %x, want the scan once", got)
	}

	r.mu.Lock()
	r.fd = -1
	r.mu.Unlock()
	feed(t, r, packet(cmdReset, nil))
	time.Sleep(retakeAfter * (retakeTries + 10))
	r.mu.Lock()
	failed := r.retakeFailed
	r.fd = up
	r.mu.Unlock()
	if failed != retakeTries {
		t.Fatalf("a controller that stays down was tried %d times, want %d", failed, retakeTries)
	}

	feed(t, r, packet(cmdReset, nil))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open = false // the timer this started has nothing left to do
	if r.retakeFailed != 0 {
		t.Fatal("the next reset does not start the count again")
	}
}
