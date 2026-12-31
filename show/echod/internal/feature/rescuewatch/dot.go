//go:build linux && !spot && !panel

package rescuewatch

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/busy"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/internal/lib/g711"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wifi"
	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// script is the image's way into its rescue system; an image without a rescue system has none. A variable for the
// tests.
var script = "/usr/local/sbin/techo5-rescue-now"

const (
	// returns is where the rescue system counts its returns that did not help (rescue.dataReturns).
	returns = "/data/misc/echolocal/rescue-returns"
)

func init() {
	component.Register(component.Network, newWatcher(), component.Order(97))
}

// watcher is the component: the watching, and the switch in Home Assistant that turns it off.
type watcher struct{ auto *esphome.Switch }

func newWatcher() *watcher {
	w := &watcher{auto: &esphome.Switch{Base: esphome.Base{
		ObjectID: "rescue_without_wifi", Name: "Rescue Mode when Wi-Fi is lost", Icon: "mdi:lifebuoy",
		Category: esphome.CategoryConfig,
	}}}
	w.auto.OnCommand = func(on bool) {
		if err := config.Set().Rescue().Stays(!on); err != nil {
			slog.Error("rescuewatch: saving the switch failed", "err", err)
		}
		w.auto.Set(!config.Get().Rescue.Stays)
	}
	return w
}

func (*watcher) Name() string { return "rescuewatch" }

// Entities is the switch, on a device that has somewhere to go.
func (w *watcher) Entities() []esphome.Entity {
	if !has() {
		return nil
	}
	return []esphome.Entity{w.auto}
}

func (w *watcher) Restore(c config.Config) { w.auto.Set(!c.Rescue.Stays) }

// wanted is whether the switch is on. It is read from the settings the device keeps, so it holds with no
// network and after a restart.
func wanted() bool { return !config.Get().Rescue.Stays }

// Run watches the Wi-Fi.
func (*watcher) Run(ctx context.Context) error {
	if !has() {
		<-ctx.Done()
		return nil
	}
	w := &watch{
		now: time.Now,
		online: func(ctx context.Context) bool {
			// Both: a fixed address stays on the interface without a network.
			st := wifi.Current(ctx)
			return st.Connected && st.Address != ""
		},
		wanted:   wanted,
		held:     held,
		ready:    func(ctx context.Context) error { return run(ctx, "--check-nowifi") },
		announce: announce,
		enter:    func(ctx context.Context) error { return run(ctx, "--no-wifi") },
		forget: func() error {
			if err := beenOnline(); err != nil {
				return err
			}
			if err := os.Remove(returns); !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		},
		wait: heard,
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			w.look(ctx)
		}
	}
}

func run(ctx context.Context, arg string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, script, arg).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", script, arg, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// held is what a restart now would cut off: an update, somebody setting up the Wi-Fi (over Bluetooth, for
// one), a running timer, an alarm within alarmAhead, and all a reboot by the boot scripts waits for (music, a
// call).
func held() string {
	if update.Installing() {
		return "update"
	}
	if _, err := os.Stat(wifi.SetupFlag); err == nil {
		return "setup"
	}
	now := time.Now()
	s := busy.Look(now)
	if !s.NextTimer.IsZero() {
		return "timer"
	}
	if alarmSoon(s.NextAlarm, now) {
		return "alarm"
	}
	if why := busy.Reasons(s, now); len(why) > 0 {
		return why[0]
	}
	return ""
}

// The sentence said before the restart, per language (tools/make-offline-prompts.py, which has what each
// says): 8-bit mu-law at 16 kHz.
//
//go:embed say/*.ulaw
var sayFiles embed.FS

const sayRate = 16000

// said is the sentence in the chosen language, English where none is chosen; none for a language there is no
// clip in, which leaves the tone.
func said() []speaker.Note {
	lang, _, _ := strings.Cut(config.Get().Screen.Language, "-")
	if lang == "" {
		lang = "en"
	}
	b, err := sayFiles.ReadFile("say/" + lang + ".ulaw")
	if err != nil || len(b) == 0 {
		return nil
	}
	// Up to the speaker's rate by straight lines between samples, as the other spoken prompts are.
	k := speaker.Rate / sayRate
	out := make([]int16, 0, k*len(b))
	for i, code := range b {
		s := int(g711.ULawDecode(code))
		next := s
		if i+1 < len(b) {
			next = int(g711.ULawDecode(b[i+1]))
		}
		for j := range k {
			out = append(out, int16(s+(next-s)*j/k))
		}
	}
	return []speaker.Note{speaker.Synth(out)}
}

func announce() {
	if config.Quiet() {
		return
	}
	speaker.Sound().Chime(append(append([]speaker.Note{}, speaker.ToneTrouble...), said()...))
}
