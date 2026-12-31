// Only with the tag of the system the device runs: the updater's files are chosen by it, and a program built
// without it would refuse every system of a release, or take another device's.

//go:build linux && dot

// Command techo5-rescue is the program of the rescue system an Echo 2nd gen keeps in its second boot partition
// (internal/rescue). Its init runs it:
//
//	techo5-rescue decide --misc DEV --store DIR --p12 DEV   back to TECHO5, or stay? (exit status)
//	techo5-rescue serve --root DIR                          the network and the page
//	techo5-rescue join --root DIR                           once onto a known network, at the test start
//	techo5-rescue check IMAGE...                            whether a boot image would be taken, for a person
//
// decide's exit status is 0 when the bootloader has been told to start TECHO5, and the init restarts; 10 to
// stay in the rescue system; and 20 when something failed, which means staying as well. serve runs until it is
// stopped. join's exit status is 0 when it got onto a network and left the mark that this system comes back by
// itself. With a root other than / they run on the files below that and leave the machine's network alone.
//
// The page is at http://rescue-mode.local on a network the device knows, and at http://192.168.77.1 on the one
// it opens itself, an open one. There is no password: a press of the action button approves the browser that
// waits. internal/rescue says more.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/rescue"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "decide":
		os.Exit(decide(args))
	case "serve":
		if err := serve(args); err != nil {
			slog.Error("rescue: the page ended", "err", err)
			os.Exit(1)
		}
	case "join":
		if err := join(args); err != nil {
			slog.Error("rescue: not on a network", "err", err)
			os.Exit(1)
		}
	case "check":
		os.Exit(check(args))
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: techo5-rescue decide|serve|join|check [options]")
	os.Exit(rescue.ExitError)
}

func decide(args []string) int {
	p := rescue.DefaultPaths("/")
	f := flag.NewFlagSet("decide", flag.ContinueOnError)
	f.StringVar(&p.Misc, "misc", p.Misc, "the misc partition")
	f.StringVar(&p.Recovery, "p12", p.Recovery, "TECHO5's boot partition")
	store := f.String("store", p.Store, "the slot store's directory, or where it is mounted")
	if err := f.Parse(args); err != nil {
		return rescue.ExitError
	}
	p.Store = rescue.StoreAt(*store)
	code, why, err := rescue.Decide(rescue.NewGuard(p))
	fmt.Fprintf(os.Stderr, "techo5-rescue: %s\n", rescue.Verdict(code, why, err))
	return code
}

func serve(args []string) error {
	f := flag.NewFlagSet("serve", flag.ContinueOnError)
	root := f.String("root", "/", "where the device's files are")
	listen := f.String("listen", ":80", "where the page listens")
	if err := f.Parse(args); err != nil {
		return err
	}
	p := rescue.DefaultPaths(*root)
	p.Store = rescue.StoreAt(p.Store)

	log := rescue.NewLog(os.Stderr)
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))

	var host rescue.Host = rescue.Device{}
	if filepath.Clean(*root) != "/" {
		host = rescue.Nowhere{}
	}
	debug.SetMemoryLimit(64 << 20) // of 512 MB, most of it the kernel's page cache while a system is unpacked
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	g := rescue.NewGuard(p)
	return rescue.NewServer(g, rescue.NewConnection(host, g, log), host, log, rescue.Why(p)).Serve(ctx, *listen)
}

// join takes at most as long as the test start may wait for it; the init ends it a little after that.
func join(args []string) error {
	f := flag.NewFlagSet("join", flag.ContinueOnError)
	root := f.String("root", "/", "where the device's files are")
	if err := f.Parse(args); err != nil {
		return err
	}
	p := rescue.DefaultPaths(*root)
	p.Store = rescue.StoreAt(p.Store)

	log := rescue.NewLog(os.Stderr) // which keeps names of networks and passwords out
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))

	var host rescue.Host = rescue.Device{}
	if filepath.Clean(*root) != "/" {
		host = rescue.Nowhere{}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	c := rescue.NewConnection(host, rescue.NewGuard(p), log)
	c.JoinFor = 35 * time.Second
	return rescue.JoinOnce(ctx, c)
}

func check(files []string) int {
	if len(files) == 0 {
		usage()
	}
	var errs []error
	for _, file := range files {
		text, err := rescue.CheckImage(file, rescue.DefaultPaths("/"))
		fmt.Printf("%s: %s\n", file, text)
		errs = append(errs, err)
	}
	if errors.Join(errs...) != nil {
		return 1
	}
	return 0
}
