//go:build linux

package rescue

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Host is what this package asks of the device beside files: commands, programs that keep running, a
// restart. The tests bring a device of their own.
type Host interface {
	// Run runs a command to its end and gives what it printed.
	Run(ctx context.Context, name string, args ...string) (string, error)

	// Start starts a program that runs until it is stopped; line, when not nil, gets each line it prints.
	Start(name string, args []string, line func(string)) (Proc, error)

	// Restart restarts the device.
	Restart() error
}

// Proc is a program Host started.
type Proc interface {
	Stop()
	Exited() <-chan struct{}
}

// Device is the Host of a real one.
type Device struct{}

// busybox is the init's own shell, in every image: what has no program of its own is one of its applets.
const busybox = "/bin/busybox.static"

func command(name string, args []string) []string {
	if _, err := exec.LookPath(name); err != nil && exists(busybox) {
		return append([]string{busybox, name}, args...)
	}
	return append([]string{name}, args...)
}

// Run gives a command ten seconds unless ctx says otherwise. An error names the command and not its
// arguments, which may say more than the log should.
func (Device) Run(ctx context.Context, name string, args ...string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	argv := command(name, args)
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}

// Start starts name in a process group of its own. A program an earlier run of this one left behind is
// ended by whoever starts its successor (Network.clear): the init starts this program again after a crash.
func (Device) Start(name string, args []string, line func(string)) (Proc, error) {
	argv := command(name, args)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out *os.File
	if line != nil {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		cmd.Stdout, cmd.Stderr, out = w, w, r
		defer w.Close()
	}
	if err := cmd.Start(); err != nil {
		if out != nil {
			out.Close()
		}
		return nil, fmt.Errorf("starting %s: %w", name, err)
	}
	p := &proc{cmd: cmd, done: make(chan struct{})}
	if out != nil {
		go func() {
			defer out.Close()
			for s := bufio.NewScanner(out); s.Scan(); {
				line(s.Text())
			}
			_, _ = io.Copy(io.Discard, out) // past a line too long to scan: a full pipe would stop the program
		}()
	}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

type proc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *proc) Exited() <-chan struct{} { return p.done }

func (p *proc) Stop() {
	select {
	case <-p.done:
		return // its number may be another program's by now
	default:
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		_ = syscall.Kill(-p.cmd.Process.Pid, sig)
		select {
		case <-p.done:
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// Restart restarts at once, with everything written on the flash: there is nothing here to shut down.
func (Device) Restart() error {
	unix.Sync()
	return unix.Reboot(unix.LINUX_REBOOT_CMD_RESTART)
}

// Nowhere is the Host of a run on files (serve --root): it does nothing and says so.
type Nowhere struct{}

func (Nowhere) Run(_ context.Context, name string, args ...string) (string, error) {
	return "", fmt.Errorf("%s: not run away from the device", name)
}

func (Nowhere) Start(name string, _ []string, _ func(string)) (Proc, error) {
	return nil, fmt.Errorf("%s: not started away from the device", name)
}

func (Nowhere) Restart() error {
	slog.Warn("a restart, away from the device: nothing happens")
	return nil
}

// --- The light ring.

// Light is a state the ring shows.
type Light int

const (
	LightSearch Light = iota // looking for a network it knows
	LightAP                  // its own network is open
	LightReady               // on a network, waiting for somebody
	LightWork                // installing: do not pull the plug
	LightFault               // the last thing failed, or there is no way to reach it
	LightKey                 // a key waits for the action button
)

// Indicator is how a device shows that it is in this system: the ring here, a screen elsewhere.
type Indicator interface {
	Show(Light)
	// Flash is a short sign that the button approved somebody.
	Flash()
}

// The colors, each a red, green and blue. The device breathes yellow all the while it is in this system, so
// that it is seen at once; only what asks for more than that looks otherwise: orange, steady, while something
// is written, and white while a key waits for the button.
var (
	yellow = [3]byte{0xFF, 0xB0, 0x00}
	lights = map[Light][3]byte{
		LightSearch: yellow,
		LightAP:     yellow,
		LightReady:  yellow,
		LightWork:   {0xFF, 0x60, 0x00},
		LightFault:  yellow,
		LightKey:    {0x50, 0x50, 0x50}, // white, dimmed
	}
	flashColor = [3]byte{0x00, 0xFF, 0x40}
)

func breathes(l Light) bool { return l != LightWork && l != LightKey }

const (
	ringSegments = 12 // how many lights the ring has

	breath     = 3 * time.Second // one time darker and lighter again
	breathLow  = 0.12            // how much of the color the darkest moment keeps
	breathStep = 50 * time.Millisecond
	flashFor   = 800 * time.Millisecond
)

// Ring shows one state at a time. The driver keeps what it was given, so a state is there as soon as it is
// shown; Animate has the ring breathe. It is the one driver of this board, in a few lines: hardware/led knows
// them all and brings the daemon with it.
type Ring struct {
	g *Guard

	mu      sync.Mutex
	taken   bool
	state   Light
	flashed time.Time // until when a flash is on
	last    string    // the frame on it
}

// Show lights the whole ring in the state's color. A device whose ring is not there is not told on: the page
// says the same. Another state than before cuts a flash short: it is news.
func (r *Ring) Show(l Light) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l != r.state {
		r.flashed = time.Time{}
	}
	r.state = l
	if time.Now().Before(r.flashed) {
		return // Animate comes back to the state after the flash
	}
	r.write(lights[l], 1)
}

// Flash lights the ring green for a moment.
func (r *Ring) Flash() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flashed = time.Now().Add(flashFor)
	r.write(flashColor, 1)
}

// Animate has the ring breathe, and ends a flash, until ctx ends.
func (r *Ring) Animate(ctx context.Context) {
	start := time.Now()
	for ctx.Err() == nil {
		sleep(ctx, breathStep)
		r.frame(time.Since(start))
	}
}

// frame puts on the ring what belongs there a while after Animate started.
func (r *Ring) frame(since time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.taken || time.Now().Before(r.flashed) {
		return
	}
	level := 1.0
	if breathes(r.state) {
		level = breathLevel(since)
	}
	c := lights[r.state]
	if frame := ringFrame(c, level); frame != r.last {
		r.write(c, level)
	}
}

// breathLevel is how bright the breathing ring is, between breathLow and 1.
func breathLevel(since time.Duration) float64 {
	wave := (1 - math.Cos(2*math.Pi*float64(since%breath)/float64(breath))) / 2
	return breathLow + (1-breathLow)*wave
}

func ringFrame(c [3]byte, level float64) string {
	at := func(v byte) byte { return byte(math.Round(float64(v) * level)) }
	return strings.Repeat(fmt.Sprintf("%02x%02x%02x", at(c[0]), at(c[1]), at(c[2])), ringSegments) + "\n"
}

// write puts one color on the ring. With r.mu held.
func (r *Ring) write(c [3]byte, level float64) {
	if !r.taken {
		// The kernel animates the ring until it is told not to. led_current is Amazon's 3.18 driver's: the one
		// of Linux 6.1 has none and writes at full current already.
		_ = r.g.PutRing("boot_animation", "0")
		_ = r.g.PutRing("led_current", "0")
		r.taken = true
	}
	r.last = ringFrame(c, level)
	_ = r.g.PutRing("frame", r.last)
}
