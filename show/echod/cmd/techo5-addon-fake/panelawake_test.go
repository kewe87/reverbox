package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The fake says whether the home view keeps the screen awake.
func TestTheFakeHomeviewAwake(t *testing.T) {
	c, keys, out, done := fakeDrawingManifest(t, `"screen","panel","panel.home","panel.awake"`, "", "show", drawing{})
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
	_, _ = io.WriteString(keys, "homeview on\n")
	if e := next(); e.Event != addonapi.EventPanelOffer {
		t.Fatalf("%+v, not an offer", e)
	}
	if _, err := c.PanelTake(ctx); err != nil {
		t.Fatal(err)
	}
	next()

	_, _ = io.WriteString(keys, "homeview awake\n")
	waitFor(t, out, "not awake: the screen dims")
	if err := c.PanelAwake(ctx, true); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(keys, "homeview awake\n")
	waitFor(t, out, "awake: the view keeps the screen")
	_, _ = io.WriteString(keys, "quit\n")
	<-done
}
