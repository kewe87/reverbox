//go:build linux

package rescue

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// showAir is air for a Show: its own network is on ap0, which the package's script has the driver make.
type showAir struct {
	*air
	dir string // of the network interfaces
}

func (a showAir) Run(ctx context.Context, name string, args ...string) (string, error) {
	if name == apScript {
		if err := os.MkdirAll(filepath.Join(a.dir, args[0]), 0o755); err != nil {
			return "", err
		}
	}
	return a.air.Run(ctx, name, args...)
}

func (a showAir) Start(name string, args []string, line func(string)) (Proc, error) {
	args = slices.Clone(args)
	if i := slices.Index(args, "-i"); i >= 0 && args[i+1] == "ap0" {
		args[i+1] = ap
	}
	return a.air.Start(name, args, line)
}

func showConnection(t *testing.T) (*Connection, showAir) {
	t.Helper()
	g := show(t, "athena")
	put(t, filepath.Join(g.p.Net, station, "address"), []byte("02:00:00:00:be:ef\n"))
	a := showAir{&air{t: t, networks: map[string]string{}, running: map[string]*fakeProc{}}, g.p.Net}
	c := NewConnection(a, g, NewLog(os.Stderr))
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(c.Log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	c.JoinFor, c.APFor, c.APStart, c.Poll = 200*time.Millisecond, 2*time.Second, 200*time.Millisecond, 2*time.Millisecond
	c.Serve = func(ctx context.Context) error { <-ctx.Done(); return nil }
	c.Announce = func(ctx context.Context, _, _ string, _ func([]string)) error { <-ctx.Done(); return nil }
	return c, a
}

// On a Show the device's own network opens only when it was asked for.
func TestShowOwnNetworkOnlyWhenAsked(t *testing.T) {
	c, a := showConnection(t)
	start(t, c)
	waitFor(t, "a look that found nothing", netIs(c, NetNone))
	time.Sleep(300 * time.Millisecond)
	if a.called(apScript) || c.Status().State == NetAP {
		t.Fatal("its own network opened by itself")
	}
	c.OpenAP()
	waitFor(t, "its own network", netIs(c, NetAP))
	if !a.called(apScript+" ap0") || !a.called("ifconfig ap0 "+apAddress) {
		t.Errorf("calls: %v", a.calls)
	}
}

// Wi-Fi typed on the screen: a wrong password changes nothing, the right one is kept in userdata and in the store.
func TestShowJoinsFromTheScreen(t *testing.T) {
	c, a := showConnection(t)
	home := Network{"Example Home", sampleKey(2)}
	a.add(home)
	var modes []bool
	c.Guard.p.Screen.Remount = func(rw bool) error { modes = append(modes, rw); return nil }
	start(t, c)
	waitFor(t, "a look that found nothing", netIs(c, NetNone))
	file := filepath.Join(c.Guard.p.Data, dataWifi)
	if err := c.Join(Network{home.SSID, sampleKey(3)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the refusal", func() bool { return c.Status().Failed == home.SSID })
	if exists(file) {
		t.Error("a network that was not joined was kept")
	}
	waitFor(t, "the join to be free", func() bool { return c.Join(home) == nil })
	waitFor(t, "the network", netIs(c, NetHome))
	waitFor(t, "it to be kept", func() bool { return exists(file) })
	waitFor(t, "the store read-only again", func() bool { return len(modes) >= 2 && !modes[len(modes)-1] })
	if a.called(apScript) {
		t.Error("its own network was opened")
	}
}
