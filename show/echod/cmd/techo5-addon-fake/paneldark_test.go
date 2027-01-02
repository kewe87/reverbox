//go:build reverbox

package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The fake puts the screen out and lights it, and the home view hears of it and says when it has drawn.
func TestTheFakeHomeviewDark(t *testing.T) {
	c, keys, out, done := fakeDrawingManifest(t, `"screen","panel","panel.home"`, "", "show", drawing{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	panels := c.WatchPanel()
	_, _ = io.WriteString(keys, "homeview on\n")
	<-panels
	if _, err := c.PanelTake(ctx); err != nil {
		t.Fatal(err)
	}
	dark := func(want bool) {
		t.Helper()
		for {
			select {
			case ev := <-c.Events():
				if ev.Event != addonapi.EventPanelDark {
					continue
				}
				var v addonapi.PanelDark
				if err := ev.Decode(&v); err != nil || v.Dark != want {
					t.Fatalf("%+v, %v; want %v", v, err, want)
				}
				return
			case <-ctx.Done():
				t.Fatal("no panel.dark")
			}
		}
	}
	_, _ = io.WriteString(keys, "homeview dark\n") // the page is still loading: nothing to stop yet
	dark(true)
	if err := c.PanelDrawn(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(keys, "homeview light\n")
	dark(false)
	_, _ = io.WriteString(keys, "homeview drawn\n")
	waitFor(t, out, "not drawn yet")
	if err := c.PanelDrawn(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(keys, "homeview drawn\n")
	waitFor(t, out, "drawn: nothing to wait for")
	_, _ = io.WriteString(keys, "quit\n")
	<-done
}
