//go:build linux && !dot && !spot && !panel

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A start does not have to leave the backlight on: with the screen off before, the Show 5 came up with level
// 0 and the whole rescue screen was there and dark. The node's name differs between boards and kernels, so
// every backlight that is there is taken: the class of the mainline kernels, and the vendor 4.9's LED.
var backlights = []string{"class/backlight/*", "class/leds/lcd-backlight"}

// wake is how long a panel is given at its full level on the way up from 0: some Show 8 panels do not follow
// any lower level until then (internal/hardware/screen, SetBacklight).
const wake = 20 * time.Millisecond

// lightScreen makes every backlight below sys visible, at half its range or more, and says whether it found
// one. What cannot be read or written is left alone: the page and the keys work without a picture.
func lightScreen(sys string) bool {
	found := false
	for _, pattern := range backlights {
		dirs, _ := filepath.Glob(filepath.Join(sys, pattern))
		for _, dir := range dirs {
			top := readNumber(filepath.Join(dir, "max_brightness"))
			if top <= 0 {
				continue
			}
			found = true
			set := func(name string, n int) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(n)), 0o644); err != nil {
					slog.Warn("rescue: the backlight could not be set", "err", err)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "bl_power")); err == nil {
				set("bl_power", 0)
			}
			now := readNumber(filepath.Join(dir, "brightness"))
			if now >= (top+1)/2 {
				continue
			}
			if now <= 0 {
				set("brightness", top)
				time.Sleep(wake)
			}
			set("brightness", (top+1)/2)
		}
	}
	return found
}

// keepLooking lights the screen as soon as there is a backlight: at a start it can appear after the
// framebuffer did.
func keepLooking(ctx context.Context, sys string, every time.Duration, tries int) {
	for range tries {
		if lightScreen(sys) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
	slog.Warn("rescue: no backlight found")
}

// readNumber is the number a file of sysfs holds, or -1.
func readNumber(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return -1
	}
	return n
}
