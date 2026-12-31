package hass

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func lendRig(t *testing.T, expireFirst bool) (*Client, *signinHA) {
	t.Helper()
	h := newSigninHA(t)
	h.expireFirst = expireFirst
	c := signinClient(t)
	if err := c.SignIn(context.Background(), h.srv.URL, "http://dev:8181/", "the-code"); err != nil {
		t.Fatal(err)
	}
	return c, h
}

func lendErr(c *Client) error {
	_, _, _, err := c.Lend(context.Background())
	return err
}

// The access token is lent as it is while it has time left, and renewed first when it has not; the refresh
// token is not.
func TestLend(t *testing.T) {
	for _, short := range []bool{false, true} {
		c, h := lendRig(t, short)
		url, got, expires, err := c.Lend(context.Background())
		if err != nil || url != h.srv.URL || got != h.access || got == c.acc.Refresh {
			t.Errorf("short %v: %s, the access token %v, %v", short, url, got == h.access, err)
		}
		if left := time.Until(expires); left < 25*time.Minute || left > 30*time.Minute {
			t.Errorf("short %v: %v left", short, left)
		}
		if n := h.renewals.Load(); (n == 1) != short {
			t.Errorf("short %v: %d renewals", short, n)
		}
	}
}

func TestLendNothing(t *testing.T) {
	if err := lendErr(signinClient(t)); !errors.Is(err, ErrNoAccess) {
		t.Errorf("never signed in: %v", err)
	}

	c, h := lendRig(t, false)
	if err := c.Set(h.srv.URL, h.access); err != nil {
		t.Fatal(err)
	}
	if err := lendErr(c); !errors.Is(err, ErrLongLived) {
		t.Errorf("a long-lived token: %v", err)
	}

	c, _ = lendRig(t, false)
	c.Close()
	if err := lendErr(c); !errors.Is(err, ErrNoAccess) {
		t.Errorf("access being left: %v", err)
	}

	c, _ = lendRig(t, false)
	if err := c.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := lendErr(c); !errors.Is(err, ErrNoAccess) {
		t.Errorf("disconnected: %v", err)
	}
}

// A token Home Assistant refused is not lent, and one it gives after that is.
func TestLendRefused(t *testing.T) {
	c, h := lendRig(t, false)
	c.heard(c.acc.Token, false)
	if err := lendErr(c); !errors.Is(err, ErrRefused) || h.renewals.Load() != 0 {
		t.Errorf("a refused token: %v, %d renewals", err, h.renewals.Load())
	}
	c.mu.Lock()
	c.acc.Expires = time.Now()
	c.mu.Unlock()
	if err := lendErr(c); err != nil || h.renewals.Load() != 1 {
		t.Errorf("the one after it: %v, %d renewals", err, h.renewals.Load())
	}
}

// Home Assistant is asked once, not again and again: not after it took the sign-in back, and for a minute
// not after a renewal that failed or an address it does not let in.
func TestLendDoesNotKeepAsking(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"signed out": {http.StatusBadRequest, `{"error":"invalid_grant"}`, ErrSignedOut},
		"banned":     {http.StatusForbidden, "", ErrResting},
		"starting":   {http.StatusBadGateway, "", ErrResting},
	} {
		c, _ := lendRig(t, true)
		var asked atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			asked.Add(1)
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		c.acc.URL = srv.URL
		for range 5 {
			if err := lendErr(c); !errors.Is(err, tc.want) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if n := asked.Load(); n != 1 {
			t.Errorf("%s: asked %d times", name, n)
		}
		srv.Close()
		if tc.want == ErrResting {
			c.mu.Lock()
			was := c.restUntil
			c.restUntil = time.Now()
			c.mu.Unlock()
			if left := time.Until(was); left < 50*time.Second || left > lendRest {
				t.Errorf("%s: rests for %v", name, left)
			}
		}
	}

	// The device's own request that is not let in stops the lending as well.
	c, _ := lendRig(t, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	c.acc.URL = srv.URL
	_, _ = c.State("light.x")
	if err := lendErr(c); !errors.Is(err, ErrResting) {
		t.Errorf("after a 403: %v", err)
	}
}
