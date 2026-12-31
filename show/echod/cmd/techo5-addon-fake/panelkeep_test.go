package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The fake puts what the view claimed to it, and takes the panel back for what it did not claim and for a
// view that does not answer.
func TestTheFakeHomeviewKeep(t *testing.T) {
	c, keys, out, done := fakeDrawingManifest(t, `"screen","panel","panel.home","panel.keep"`, `,"keeps":["alarm"]`, "show", drawing{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	panels := c.WatchPanel()
	next := func() addonapi.PanelEvent {
		t.Helper()
		select {
		case e := <-panels:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no panel event")
		}
		return addonapi.PanelEvent{}
	}
	asked := func() addonapi.PanelKeep {
		t.Helper()
		for {
			select {
			case ev := <-c.Events():
				if ev.Event != addonapi.EventPanelKeep {
					continue
				}
				var k addonapi.PanelKeep
				if err := ev.Decode(&k); err != nil {
					t.Fatal(err)
				}
				return k
			case <-time.After(5 * time.Second):
				t.Fatal("no panel.keep")
			}
		}
	}
	take := func() {
		t.Helper()
		if e := next(); e.Event != addonapi.EventPanelOffer {
			t.Fatalf("%+v, not an offer", e)
		}
		if _, err := c.PanelTakeKeeping(ctx, addonapi.KeepAlarm); err != nil {
			t.Fatal(err)
		}
		if e := next(); !e.State.Active {
			t.Fatalf("%+v", e)
		}
	}
	_, _ = io.WriteString(keys, "homeview on\n")
	take()

	_, _ = io.WriteString(keys, "homeview keep alarm\n")
	k := asked()
	if len(k.Show) != 1 || k.Show[0].What != addonapi.KeepAlarm || k.Show[0].Label == "" {
		t.Fatalf("%+v", k)
	}
	if err := c.PanelKept(ctx, k.Seq); err != nil {
		t.Fatal(err)
	}
	waitFor(t, out, "it confirmed: the view keeps the screen")

	// What the view ends is gone from what it is asked to show.
	if err := c.PanelAct(ctx, k.Seq, addonapi.ActRingSnooze); err != nil {
		t.Fatal(err)
	}
	if left := asked(); len(left.Show) != 0 {
		t.Fatalf("still up: %+v", left)
	}
	waitFor(t, out, "panel.act ring.snooze: the device does it")
	if err := c.PanelAct(ctx, k.Seq, addonapi.ActRingStop); err == nil {
		t.Fatal("an old seq ended something")
	}

	_, _ = io.WriteString(keys, "homeview keep voice\n")
	if e := next(); e.State != (addonapi.PanelState{Reason: addonapi.PanelReasonVoice}) {
		t.Fatalf("unclaimed: %+v", e)
	}

	_, _ = io.WriteString(keys, "homeview offer\n")
	take()
	_, _ = io.WriteString(keys, "homeview keep alarm\n")
	asked() // and not answered
	if e := next(); e.State != (addonapi.PanelState{Reason: addonapi.PanelReasonPreempted}) {
		t.Fatalf("unanswered: %+v", e)
	}
	waitFor(t, out, "no panel.kept in time")

	_, _ = io.WriteString(keys, "quit\n")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
