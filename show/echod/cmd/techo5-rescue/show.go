//go:build linux && !dot && !spot && !panel

// Command techo5-rescue on a device with a screen (Echo Show 5 and 8) is the rescue system's program: the
// page a phone opens (internal/rescue) and the same on the device's own screen (internal/rescue/panel). The
// package's start.sh runs it.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/screen"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
	"github.com/HuskerMinion/techo5/echod/internal/rescue"
	"github.com/HuskerMinion/techo5/echod/internal/rescue/panel"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("rescue: ended", "err", err)
		os.Exit(1)
	}
}

type options struct {
	root, listen, board, reason, ready, lang string
	noScreen                                 bool
}

func run(args []string) error {
	var o options
	if len(args) == 0 || args[0] != "serve" {
		return errors.New("usage: techo5-rescue serve --board athena|cronos|checkers [options]")
	}
	f := flag.NewFlagSet("serve", flag.ContinueOnError)
	f.StringVar(&o.root, "root", "/", "where the device's files are")
	f.StringVar(&o.listen, "listen", ":80", "where the page listens")
	f.StringVar(&o.board, "board", "", "athena, cronos or checkers")
	f.StringVar(&o.reason, "reason", "", "why the device is here: why_asked, why_no_wifi or why_no_system")
	f.StringVar(&o.ready, "ready", "", "a file written once the program is up, for the loader that waits")
	f.StringVar(&o.lang, "lang", "", "the screen's language at first: en or de (default: the device's own)")
	f.BoolVar(&o.noScreen, "no-screen", false, "the page only")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return serve(ctx, o)
}

func serve(ctx context.Context, o options) error {
	release, build := kernel()
	b, err := rescue.ShowBoard(o.board, mainline(release))
	if err != nil {
		return err
	}
	real := o.root == "/"
	var host rescue.Host = rescue.Device{}
	if !real {
		host = rescue.Nowhere{}
	}
	// The Show 5s' slots only start under the kernel they were made for.
	if b.RootfsKey == "arm-cronos618" || b.RootfsKey == "arm-checkers618" {
		b.KernelRelease, b.KernelBuild = release, build
	}
	if real {
		b.Remount = func(rw bool) error {
			mode := "remount,ro"
			if rw {
				mode = "remount,rw"
			}
			_, err := host.Run(context.Background(), "mount", "-o", mode, "/store")
			return err
		}
	}
	p := rescue.ShowPaths(o.root, o.board, b)

	log := rescue.NewLog(os.Stderr)
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	debug.SetMemoryLimit(128 << 20)

	g := rescue.NewGuard(p)
	why := rescue.Why(p)
	switch r := rescue.Reason(o.reason); r {
	case rescue.ReasonAsked, rescue.ReasonNoWiFi, rescue.ReasonNoSystem:
		why = r
	}
	s := rescue.NewServer(g, rescue.NewConnection(host, g, log), host, log, why)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lang, chosen := screenLanguage(o.lang, p.Data)
	if chosen {
		s.SetScreenLanguage(lang) // before the page is up, so that its first answer has it
	}

	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, o.listen) }()

	// Up means the page answers. The screen may fail and the device is still usable by phone and keys.
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
	}
	if o.ready != "" {
		if err := os.WriteFile(o.ready, []byte("up\n"), 0o644); err != nil {
			return fmt.Errorf("rescue: %w", err)
		}
	}
	if !o.noScreen && real {
		if err := onScreen(ctx, &panel.UI{B: s, Lang: lang}); err != nil {
			slog.Error("rescue: the screen cannot be used; the page and the keys remain", "err", err)
			s.OpenAP()
		}
	}
	return <-done
}

// screenLanguage is the language the screen starts in: the one asked for, else the screen language TECHO5
// keeps on userdata (data is that partition), else English. chosen is whether that is a choice somebody made,
// rather than the English the screen falls back to. Only that one setting is read, so a saved file this
// program does not otherwise understand does no harm.
func screenLanguage(asked, data string) (lang int, chosen bool) {
	if asked == "" {
		var saved struct {
			Screen struct {
				Language string `json:"language"`
			} `json:"screen"`
		}
		if b, err := os.ReadFile(filepath.Join(data, "misc", "techo5", "state.json")); err == nil {
			if json.Unmarshal(b, &saved) == nil {
				asked = saved.Screen.Language
			}
		}
	}
	if strings.HasPrefix(asked, "de") {
		return panel.German, true
	}
	return panel.English, strings.HasPrefix(asked, "en")
}

// onScreen runs the UI on the framebuffer with the touch screen.
func onScreen(ctx context.Context, ui *panel.UI) error {
	d, err := screen.OpenStill()
	if err != nil {
		return err
	}
	defer d.Close()
	safe.Go("rescue backlight", func() { keepLooking(ctx, "/sys", time.Second, 30) })

	touches := make(chan panel.Touch, 8)
	var down atomic.Int64 // when the finger came down, in nanoseconds since start
	start := time.Now()
	t := touch.Get()
	if err := t.Start(ctx); err != nil {
		// A picture without touch still says the network's name; the keys and a phone do the rest.
		slog.Error("rescue: no touch screen", "err", err)
		ui.B.OpenAP()
	} else {
		t.Down.Listen(func(landed bool) {
			if landed {
				down.Store(int64(time.Since(start)))
			}
		})
		t.Gestures.Listen(func(g touch.Gesture) {
			if g.Kind != touch.Tap {
				return
			}
			select {
			case touches <- panel.Touch{At: image.Pt(g.X, g.Y), Down: start.Add(time.Duration(down.Load()))}:
			default:
			}
		})
		go func() {
			if err := t.Run(ctx); err != nil && ctx.Err() == nil {
				slog.Error("rescue: the touch screen stopped", "err", err)
			}
		}()
	}
	return ui.Run(ctx, d, touches)
}

// kernel is uname's release, and the number of its version ("#3 SMP ..." is "3").
func kernel() (release, build string) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", ""
	}
	release = unix.ByteSliceToString(u.Release[:])
	version := strings.TrimPrefix(unix.ByteSliceToString(u.Version[:]), "#")
	end := 0
	for end < len(version) && version[end] >= '0' && version[end] <= '9' {
		end++
	}
	return release, version[:end]
}

// mainline is whether a release is TECHO5's own kernel rather than the vendor's 4.9.
func mainline(release string) bool { return !strings.HasPrefix(release, "4.") }
