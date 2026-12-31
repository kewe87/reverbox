package mute

import (
	"path/filepath"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// lamp takes a brightness only while the microphones are cut, as a driver may that keeps the dark lamp as
// it was.
type lamp struct {
	line   *esphome.Switch
	bright bool
}

func (l *lamp) SetBright(on bool) error {
	if l.line.Get() {
		l.bright = on
	}
	return nil
}
func (l *lamp) Bright() (bool, error) { return l.bright, nil }

// flat is a lamp with one level: it always reads bright.
type flat struct{}

func (flat) SetBright(bool) error  { return nil }
func (flat) Bright() (bool, error) { return true, nil }
func (flat) OneLevel() bool        { return true }

func TestTheChosenBrightnessIsKeptWhileTheLampIsDark(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	sw := &esphome.Switch{}
	l := &lamp{line: sw, bright: true}
	m := &Mute{sw: sw, led: l, brightness: &esphome.Select{}}

	m.setBrightness(dim)
	if got := m.brightness.Get(); got != dim {
		t.Fatalf("chosen while live: shown %q, want %q", got, dim)
	}
	if config.Get().Microphone.LEDBright {
		t.Fatal("the choice was not saved")
	}

	// The mute comes on: the choice goes on the lamp, and what the lamp reads is what is shown.
	sw.Set(true)
	m.applyBrightness(config.Get().Microphone.LEDBright)
	if l.bright || m.brightness.Get() != dim {
		t.Fatalf("muted: lamp bright %v, shown %q", l.bright, m.brightness.Get())
	}
}

func TestALampWithOneLevelReadsBright(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
	m := &Mute{sw: &esphome.Switch{}, led: flat{}, brightness: &esphome.Select{}}
	m.setBrightness(dim)
	if got := m.brightness.Get(); got != bright {
		t.Fatalf("shown %q, want %q", got, bright)
	}
}
