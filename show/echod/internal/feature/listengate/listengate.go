//go:build !dot && (!reverbox || panel)

// Package listengate keeps a device with a screen from listening while the screen is off, for those
// who turn that on (Listen only while the screen is on; off by default, on for a reverbox panel,
// config/profile_reverbox_panel.go). The wake word is then not
// heard and the device takes no part in which device answers, as its microphones hand on silence
// (mic.SetDeaf); a panel's app lets the Android microphone go meanwhile. The mute is something else
// and is left as it is.
//
// Anything that is using the microphone goes on: a voice request with its follow-up, a ring (whose
// stop word has to work), a call, talking through a camera, the baby monitor, takes being recorded.
// The microphones go quiet once it is over.
package listengate

import (
	"context"
	"log/slog"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/babymon"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/feature/takes"
	"github.com/HuskerMinion/techo5/echod/internal/feature/talkback"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
)

func init() {
	component.Register(component.Device, Get(), component.Order(84))
}

const (
	// every is how often the screen and the rest are looked at: how long a lit screen waits to be
	// listened at, at most, and as long again for the app to take the microphone up.
	every = 200 * time.Millisecond

	// tail is how long after the last use of the microphone it stays open on a dark screen, over the
	// gap between a reply and the question that follows it.
	tail = 2 * time.Second
)

// Gate is the setting and what it has the microphones doing.
type Gate struct {
	sw *esphome.Switch

	lit   func() bool     // the screen is lit
	busy  func() bool     // something is using the microphone
	apply func(deaf bool) // silences the microphones, or not

	mu     sync.Mutex
	only   bool
	busyAt time.Time
	deaf   bool
}

var (
	once   sync.Once
	shared *Gate
)

// Get returns the gate.
func Get() *Gate {
	once.Do(func() { shared = build(lit, inUse, apply) })
	return shared
}

func build(lit, busy func() bool, apply func(bool)) *Gate {
	g := &Gate{lit: lit, busy: busy, apply: apply}
	g.sw = &esphome.Switch{
		Base: esphome.Base{ObjectID: "listen_only_with_screen_on", Name: "Listen only while the screen is on",
			Icon: "mdi:monitor-eye", Category: esphome.CategoryConfig},
		OnCommand: g.SetOn,
	}
	return g
}

// lit is the backlight up, and on a panel Android's display on too: an app that can only dim its
// screen to black is at a backlight of nothing.
func lit() bool {
	level, err := screen.Backlight()
	return err != nil || (level > 0 && displayOn())
}

func inUse() bool {
	return voice.Get().Busy() || ring.IsSounding() || phone.Get().Busy() || talkback.Get().Busy() ||
		babymon.Listening() || takes.Get().Holding()
}

func apply(deaf bool) {
	mic.SetDeaf(deaf)
	tellApp(deaf)
}

func (g *Gate) Name() string { return "listen with the screen" }

func (g *Gate) Entities() []esphome.Entity { return []esphome.Entity{g.sw} }

func (g *Gate) Restore(c config.Config) {
	g.mu.Lock()
	g.only = c.Microphone.OnlyScreenOn
	g.mu.Unlock()
	g.sw.Set(c.Microphone.OnlyScreenOn)
}

// SetOn saves the setting and takes it up at once.
func (g *Gate) SetOn(on bool) {
	if err := config.Set().Microphone().OnlyScreenOn(on); err != nil {
		slog.Error("saving a setting failed", "setting", "listen only with screen on", "err", err)
		g.sw.Set(!on)
		return
	}
	g.mu.Lock()
	g.only = on
	g.mu.Unlock()
	g.sw.Set(on)
	slog.Info("setting changed", "setting", "listen only with screen on", "using", on)
	g.look(time.Now())
}

// On is the setting, for the screen's own settings.
func (g *Gate) On() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.only
}

// look silences the microphones or lets them be heard, for how things stand now.
func (g *Gate) look(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	deaf := false
	if g.only {
		if g.busy() {
			g.busyAt = now
		}
		deaf = now.Sub(g.busyAt) >= tail && !g.lit()
	}
	if deaf == g.deaf {
		return
	}
	g.deaf = deaf
	g.apply(deaf)
	slog.Info("microphones with the screen", "listening", !deaf)
}

// Run looks for as long as the daemon runs.
func (g *Gate) Run(ctx context.Context) error {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-t.C:
			g.look(now)
		}
	}
}
