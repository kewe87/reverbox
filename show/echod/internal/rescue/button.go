//go:build linux

package rescue

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

// The one button the page asks for. Which input device has it depends on the kernel, and so do the devices'
// names and numbers, so every one that says it has a key of this code is listened to. They are not grabbed.

const (
	evKey     = 1
	keyAction = 138 // KEY_HELP: the action button, the one with the dot
)

// eventSize is struct input_event's: a time of two kernel longs, then type, code and value. 16 bytes on the
// device's 32-bit kernel.
var eventSize = int(unsafe.Sizeof(unix.Timeval{})) + 8

var errNoButton = errors.New("rescue: no input device with the button can be read")

// presses says once on its channel that the key of code was pressed briefly and let go, on a device that has
// one, from now until ctx ends. A key that is held longer, or jammed, is no press.
func (g *Guard) presses(ctx context.Context, code uint16) (<-chan struct{}, error) {
	pressed := make(chan struct{}, 1)
	_, err := g.listen(ctx, code, func(f *os.File) {
		if _, ok := shortPress(f, code, longPress); ok {
			select {
			case pressed <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return pressed, nil
}

// shortPress reads f until the key of code was let go after going down here and staying down no longer than
// long, and says how long that was; not ok once there is nothing more to read. A device gives a reader only
// what happens after it was opened, so a key that is held already says no more than that it repeats and that
// it was let go: neither is a press.
func shortPress(f io.Reader, code uint16, long time.Duration) (held time.Duration, ok bool) {
	e := make([]byte, eventSize)
	var down time.Time // when the key went down while this was reading, zero while it is up
	for {
		if _, err := io.ReadFull(f, e); err != nil {
			return 0, false
		}
		value, ok := keyEvent(e, code)
		switch {
		case !ok || value > 1: // another key, or a repeat
		case value == 1:
			down = time.Now()
		case !down.IsZero():
			if held := time.Since(down); held <= long {
				return held, true
			}
			down = time.Time{}
		}
	}
}

// listen runs read, each on its own, on every input device that has the key of code, until ctx ends. done is
// closed once all of them have returned.
func (g *Guard) listen(ctx context.Context, code uint16, read func(*os.File)) (done <-chan struct{}, err error) {
	g.inputNodes()
	var readers sync.WaitGroup
	open := 0
	for _, name := range g.inputsWith(code) {
		f, err := os.Open(name)
		if err != nil {
			slog.Warn("rescue: an input device cannot be read", "device", name, "err", err)
			continue
		}
		open++
		stop := context.AfterFunc(ctx, func() { f.Close() }) // ends the read
		readers.Add(1)
		safe.Go("rescue button", func() {
			defer readers.Done()
			defer func() {
				if stop() {
					f.Close()
				}
			}()
			read(f)
		})
	}
	if open == 0 {
		return nil, errNoButton
	}
	all := make(chan struct{})
	go func() { readers.Wait(); close(all) }()
	return all, nil
}

// Button is what a person presses to show that they are at the device.
type Button interface {
	// Presses gives, for each short press that begins after the call, how long it was held. A key that is held
	// longer, or was down already, gives nothing. The channel is closed once there is nothing left to listen
	// to, by the end of ctx or because the button is gone.
	Presses(ctx context.Context) (<-chan time.Duration, error)
}

// longPress is how long a key may be down and still count: one that is held, or jammed, does not.
const longPress = 1500 * time.Millisecond

// actionButton is the device's action button.
type actionButton struct {
	g    *Guard
	long time.Duration
}

func (b actionButton) Presses(ctx context.Context) (<-chan time.Duration, error) {
	presses := make(chan time.Duration)
	done, err := b.g.listen(ctx, keyAction, func(f *os.File) {
		for {
			held, ok := shortPress(f, keyAction, b.long)
			if !ok {
				return
			}
			select {
			case presses <- held:
			case <-ctx.Done():
				return
			}
		}
	})
	if err != nil {
		return nil, err
	}
	go func() { <-done; close(presses) }()
	return presses, nil
}

// inputsWith are the nodes of the input devices that have a key of code, by what the kernel lists of them.
func (g *Guard) inputsWith(code uint16) []string {
	lists, _ := filepath.Glob(filepath.Join(g.p.InputClass, "event*", "device", "capabilities", "key"))
	var out []string
	for _, list := range lists {
		b, err := os.ReadFile(list)
		if err != nil || !hasKey(string(b), code, strconv.IntSize) { // a long is as wide as an int here
			continue
		}
		event := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(list))))
		out = append(out, filepath.Join(g.p.Input, event))
	}
	return out
}

// hasKey is whether a device's list of keys, as the kernel writes it in sysfs, has code: a bit for each key, in
// words of hex as wide as the kernel's long, the highest first and leading empty ones left out.
func hasKey(list string, code uint16, wordBits int) bool {
	longs := strings.Fields(list)
	at := len(longs) - 1 - int(code)/wordBits
	if at < 0 {
		return false
	}
	long, err := strconv.ParseUint(longs[at], 16, wordBits)
	return err == nil && long>>(int(code)%wordBits)&1 == 1
}

// keyEvent is what an event says of the key of code: 0 let go, 1 down, 2 repeats.
func keyEvent(e []byte, code uint16) (value uint32, ok bool) {
	e = e[len(e)-8:] // past the time
	if binary.NativeEndian.Uint16(e) != evKey || binary.NativeEndian.Uint16(e[2:]) != code {
		return 0, false
	}
	return binary.NativeEndian.Uint32(e[4:]), true
}

// inputNodes makes the input devices' nodes that are not there yet, from what the kernel lists.
func (g *Guard) inputNodes() {
	devs, _ := filepath.Glob(filepath.Join(g.p.InputClass, "event*", "dev"))
	for _, dev := range devs {
		major, minor, _ := strings.Cut(firstLine(dev), ":")
		a, errA := strconv.ParseUint(major, 10, 32)
		b, errB := strconv.ParseUint(minor, 10, 32)
		if errA != nil || errB != nil {
			continue
		}
		if err := g.InputNode(filepath.Base(filepath.Dir(dev)), uint32(a), uint32(b)); err != nil {
			slog.Warn("rescue: an input device's node could not be made", "err", err)
		}
	}
}
