package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// signInRig is a rig whose device gives what testdata/hasignin.json has, and counts how often it is asked.
func signInRig(t *testing.T, g func(string) Grant) (*rig, addonapi.HASignIn, *atomic.Int32) {
	t.Helper()
	b, err := os.ReadFile("testdata/hasignin.json")
	if err != nil {
		t.Fatal(err)
	}
	var in addonapi.HASignIn
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, g)
	asked := &atomic.Int32{}
	r.s.HASignIn = func(context.Context) (addonapi.HASignIn, error) { asked.Add(1); return in, nil }
	return r, in, asked
}

func TestHASignIn(t *testing.T) {
	r, in, _ := signInRig(t, everything)
	c := r.dial()
	if got, err := c.HASignIn(ctx(t)); err != nil || got.URL != in.URL || got.AccessToken != in.AccessToken || got.ExpiresIn != in.ExpiresIn {
		t.Errorf("%v %v", got, err)
	}
	// Longer than Home Assistant gives one, as a device whose clock was wrong would have it.
	long := in
	long.ExpiresIn = 1 << 30
	r.s.HASignIn = func(context.Context) (addonapi.HASignIn, error) { return long, nil }
	if got, err := c.HASignIn(ctx(t)); err != nil || got.ExpiresIn != int(addonapi.HASignInMost.Seconds()) {
		t.Errorf("%v %v", got, err)
	}
}

// Without the capability it is refused, and the device not asked: ha.read and ha.call are not enough.
func TestHASignInDenied(t *testing.T) {
	r, _, asked := signInRig(t, func(dir string) Grant {
		g := reader(dir)
		g.Caps = slices.DeleteFunc(slices.Clone(g.Caps), func(c string) bool { return c == addonapi.CapHASignIn })
		return g
	})
	if _, err := r.dial().HASignIn(ctx(t)); code(err) != addonapi.CodeDenied || asked.Load() != 0 {
		t.Errorf("%v, asked %d times", err, asked.Load())
	}
}

func TestHASignInLimited(t *testing.T) {
	r, _, asked := signInRig(t, everything)
	r.freeze()
	c := r.dial()
	for range addonapi.HASignInBurst {
		if _, err := c.HASignIn(ctx(t)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.HASignIn(ctx(t)); code(err) != addonapi.CodeRateLimited || asked.Load() != addonapi.HASignInBurst {
		t.Errorf("past the burst: %v, asked %d times", err, asked.Load())
	}
	r.advance(addonapi.HASignInEvery)
	if _, err := c.HASignIn(ctx(t)); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

// Where there is none, the add-on hears why only in words made for it. Neither those, nor the log, nor
// printing the answer has the token.
func TestHASignInKeepsQuiet(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	r, in, _ := signInRig(t, everything)
	c := r.dial()
	if _, err := c.HASignIn(ctx(t)); err != nil {
		t.Fatal(err)
	}
	r.s.HASignIn = func(context.Context) (addonapi.HASignIn, error) {
		return addonapi.HASignIn{}, errors.New("refused " + in.AccessToken)
	}
	_, err := c.HASignIn(ctx(t))
	if code(err) != addonapi.CodeUnavailable {
		t.Errorf("%v", code(err))
	}
	slog.Info("the answer", "got", in)
	for what, s := range map[string]string{"the error": fmt.Sprint(err), "the log": log.String(),
		"printed": fmt.Sprintf("%v %+v %#v %s", in, in, in, &in)} {
		if strings.Contains(s, in.AccessToken) {
			t.Errorf("%s has the token", what)
		}
	}

	r.s.HASignIn = func(context.Context) (addonapi.HASignIn, error) {
		return in, addonapi.Errorf(addonapi.CodeUnavailable, "signed out")
	}
	if got, err := c.HASignIn(ctx(t)); code(err) != addonapi.CodeUnavailable || !strings.Contains(err.Error(), "signed out") || got.AccessToken != "" {
		t.Errorf("the device's own words: %v", err)
	}
	r.s.HASignIn = nil
	if _, err := c.HASignIn(ctx(t)); code(err) != addonapi.CodeUnavailable {
		t.Errorf("a device without it: %v", err)
	}
}

// An add-on that is stopped while the device gets the token does not get it.
func TestHASignInStopped(t *testing.T) {
	r, in, _ := signInRig(t, everything)
	r.dial()
	r.s.HASignIn = func(ctx context.Context) (addonapi.HASignIn, error) {
		go r.s.Close("meals")
		<-ctx.Done()
		return in, nil
	}
	r.s.mu.Lock()
	var on *conn
	for on = range r.s.addons["meals"].conns {
	}
	r.s.mu.Unlock()
	// Not over the connection, which closes with the add-on and would hide an answer.
	if got, err := r.s.haSignInOp(on, addonapi.Request{Op: addonapi.OpHASignIn}); code(err) != addonapi.CodeUnavailable || got != nil {
		t.Errorf("err %v", err)
	}
}
