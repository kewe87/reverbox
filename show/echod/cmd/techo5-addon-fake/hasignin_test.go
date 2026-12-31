package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The fake's sign-in: the same token until it runs out, then another, none when it is told so, and never
// one in what the fake writes.
func TestTheFakeSignsIn(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the API refuses root")
	}
	dir, err := os.MkdirTemp("", "afake")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	man := filepath.Join(dir, "addon.json")
	if err := os.WriteFile(man, []byte(`{"id":"wall","version":"0.1.0","command":["wall"],"ports":[],"root":false,
	 "memory_mb":10,"api":1,"capabilities":["ha.signin"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	in, keys := io.Pipe()
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(man, "", filepath.Join(dir, "run"), "show", nil, in, out, drawing{}) }()
	waitFor(t, out, "export TECHO5_ADDON_API=")
	path := regexp.MustCompile(`TECHO5_ADDON_API=(\S+)`).FindStringSubmatch(out.String())[1]
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := addonapi.Dial(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	first, err := c.HASignIn(ctx)
	if err != nil || first.URL != "http://127.0.0.1:8123" || len(first.AccessToken) < 20 || first.ExpiresIn != 1800 {
		t.Fatalf("%v %v", first, err)
	}
	if again, err := c.HASignIn(ctx); err != nil || again.AccessToken != first.AccessToken {
		t.Errorf("another token while the first is good: %v", err)
	}
	_, _ = io.WriteString(keys, "signin http://192.0.2.1:8123\n")
	waitFor(t, out, "a made-up token for http://192.0.2.1:8123, good for 30m0s")
	_, _ = io.WriteString(keys, "signin on 20\n")
	waitFor(t, out, "good for 20s")
	next, err := c.HASignIn(ctx)
	if err != nil || next.URL != "http://192.0.2.1:8123" || next.AccessToken == first.AccessToken || next.ExpiresIn != 20 {
		t.Errorf("%v %v", next, err)
	}
	_, _ = io.WriteString(keys, "signin longlived\n")
	waitFor(t, out, "answered unavailable: this device was given a long-lived")
	if got, err := c.HASignIn(ctx); addonapi.CodeOf(err) != addonapi.CodeUnavailable || got.AccessToken != "" {
		t.Errorf("a long-lived token: %v", err)
	}
	_, _ = io.WriteString(keys, "quit\n")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, in := range []addonapi.HASignIn{first, next} {
		if strings.Contains(out.String(), in.AccessToken) {
			t.Error("a token is in what the fake wrote")
		}
	}
}
