package serve

import (
	"os"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// An add-on that starts listening while the microphones are muted waits for them: nothing flows, and
// MicWanted still says so, until it stops.
func TestMicWantedWhileMuted(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the API refuses root")
	}
	r := newRig(t, micGrant("soundai", addonapi.CapMicListen))
	t.Cleanup(func() { r.s.Close("soundai") })
	r.s.SetMic(&stubMic{})
	r.s.MicMuted(true)
	c := r.dial()
	cctx := ctx(t)

	if r.s.MicWanted() {
		t.Fatal("wanted before any add-on asked")
	}
	st, err := c.MicStart(cctx)
	if err != nil || st.Flowing || st.Reason != addonapi.MicReasonMuted {
		t.Fatalf("MicStart while muted = %+v, %v", st, err)
	}
	if !r.s.MicWanted() || len(r.s.MicListeners()) != 0 {
		t.Fatalf("wanted %v, listening %v", r.s.MicWanted(), r.s.MicListeners())
	}
	if _, err := c.MicStop(cctx); err != nil {
		t.Fatal(err)
	}
	if r.s.MicWanted() {
		t.Fatal("still wanted after mic.stop")
	}
}
