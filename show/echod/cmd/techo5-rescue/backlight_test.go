//go:build linux && !dot && !spot && !panel

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func node(t *testing.T, sys, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(sys, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for f, body := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func holds(t *testing.T, dir, file string, want int) {
	t.Helper()
	if got := readNumber(filepath.Join(dir, file)); got != want {
		t.Errorf("%s/%s is %d, want %d", filepath.Base(dir), file, got, want)
	}
}

// A start with the screen off before leaves the backlight at 0; the rescue screen turns it on, whatever the
// node is called.
func TestLightScreen(t *testing.T) {
	sys := t.TempDir()
	off := node(t, sys, "class/backlight/display-backlight", map[string]string{"brightness": "0\n", "max_brightness": "1023\n", "bl_power": "4\n"})
	other := node(t, sys, "class/backlight/another-name", map[string]string{"brightness": "3\n", "max_brightness": "255\n"})
	bright := node(t, sys, "class/backlight/bright", map[string]string{"brightness": "900\n", "max_brightness": "1023\n"})
	led := node(t, sys, "class/leds/lcd-backlight", map[string]string{"brightness": "0\n", "max_brightness": "255\n"})
	mute := node(t, sys, "class/leds/mute", map[string]string{"brightness": "0\n", "max_brightness": "255\n"})
	if !lightScreen(sys) {
		t.Fatal("no backlight found")
	}
	holds(t, off, "brightness", 512)
	holds(t, off, "bl_power", 0)
	holds(t, other, "brightness", 128)
	holds(t, bright, "brightness", 900)
	holds(t, led, "brightness", 128)
	holds(t, mute, "brightness", 0)
	if _, err := os.Stat(filepath.Join(other, "bl_power")); err == nil {
		t.Error("a file was made that the driver does not have")
	}
}

func TestLightScreenWithoutBacklight(t *testing.T) {
	sys := t.TempDir()
	if lightScreen(sys) {
		t.Error("found one in an empty tree")
	}
	broken := node(t, sys, "class/backlight/no-top", map[string]string{"brightness": "0\n"})
	if lightScreen(sys) {
		t.Error("a node without max_brightness counts")
	}
	holds(t, broken, "brightness", 0)

	done := make(chan struct{})
	go func() { keepLooking(context.Background(), sys, time.Millisecond, 3); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it does not give up")
	}
}

// The backlight can appear after the program started.
func TestLightScreenLate(t *testing.T) {
	sys := t.TempDir()
	done := make(chan struct{})
	go func() { keepLooking(context.Background(), sys, 10*time.Millisecond, 500); close(done) }()
	time.Sleep(30 * time.Millisecond)
	// In one step, so that the look does not see half of the node.
	staged := node(t, t.TempDir(), "late", map[string]string{"brightness": "0\n", "max_brightness": "100\n"})
	dir := filepath.Join(sys, "class", "backlight", "late")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it was not found")
	}
	holds(t, dir, "brightness", 50)
}
