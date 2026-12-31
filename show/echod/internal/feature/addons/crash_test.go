package addons

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// An add-on that ends on its own with an error is told of; one that is stopped is not.
func TestAnAddonsCrashIsTold(t *testing.T) {
	got := make(chan Crash, 4)
	defer Crashed.Listen(func(c Crash) { got <- c })()
	r, _ := plexRig(t)
	if err := r.m.Install(context.Background(), "techo5-plex", "0.1.0", r.shown("techo5-plex", "0.1.0"), true); err != nil {
		t.Fatal(err)
	}
	r.waitState("techo5-plex", StateRunning)

	r.procs.last().exit(errors.New("signal: segmentation fault"))
	r.waitState("techo5-plex", StateRestarting)
	eventually(t, "the crash", func() bool { return len(got) == 1 })
	c := <-got
	if c.ID != "techo5-plex" || c.Version != "0.1.0" || c.Status != "signal: segmentation fault" ||
		!strings.Contains(strings.Join(c.Log, "\n"), "started 0.1.0") {
		t.Errorf("%+v", c)
	}

	r.clock.waitPending(t, 1, restartFirst)
	r.clock.Advance(restartFirst)
	eventually(t, "the restart", func() bool { return r.procs.count() == 2 })
	if err := r.m.Stop("techo5-plex"); err != nil {
		t.Fatal(err)
	}
	r.waitState("techo5-plex", StateStopped)
	if len(got) != 0 {
		t.Errorf("a stop was told as a crash: %+v", <-got)
	}
}
