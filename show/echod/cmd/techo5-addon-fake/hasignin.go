package main

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// fakeSignIn is the device's Home Assistant sign-in as the fake has it: random tokens that no Home
// Assistant takes, each good for lasts, and never written in the log.
type fakeSignIn struct {
	url     string
	access  string
	lasts   time.Duration
	expires time.Time
	none    string // why there is no token to give, or empty
}

func newFakeSignIn() fakeSignIn {
	return fakeSignIn{url: "http://127.0.0.1:8123", lasts: addonapi.HASignInMost}
}

// SignIn answers ha.signin: the same token until it runs out, then a new one.
func (h *fakeHA) SignIn(context.Context) (addonapi.HASignIn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &h.signIn
	if s.none != "" {
		return addonapi.HASignIn{}, addonapi.Errorf(addonapi.CodeUnavailable, "%s", s.none)
	}
	if time.Until(s.expires) < time.Second {
		s.access, s.expires = rand.Text(), time.Now().Add(s.lasts)
	}
	return addonapi.HASignIn{URL: s.url, AccessToken: s.access, ExpiresIn: int(time.Until(s.expires).Round(time.Second).Seconds())}, nil
}

// signInKeys is the keyboard's signin: what ha.signin answers from here on.
func (h *fakeHA) signInKeys(rest string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &h.signIn
	what, arg, _ := strings.Cut(rest, " ")
	switch {
	case what == "on":
		lasts := addonapi.HASignInMost
		if arg != "" {
			n, err := strconv.Atoi(arg)
			if err != nil || n < 1 || n > int(addonapi.HASignInMost.Seconds()) {
				h.d.say("signin on takes for how many seconds a token is good, at most %d", int(addonapi.HASignInMost.Seconds()))
				return
			}
			lasts = time.Duration(n) * time.Second
		}
		s.none, s.lasts = "", lasts
	case what == "out" && arg == "":
		s.none = "Home Assistant no longer takes this device's sign-in"
	case what == "longlived" && arg == "":
		s.none = "this device was given a long-lived Home Assistant token, which is not passed on"
	case arg == "" && (strings.HasPrefix(what, "http://") || strings.HasPrefix(what, "https://")):
		s.none, s.url = "", what
	default:
		h.d.say("signin takes on [SECONDS], out, longlived or the address of a Home Assistant")
		return
	}
	s.expires = time.Time{} // the next one asked for is new
	if s.none != "" {
		h.d.say("ha.signin is answered unavailable: %s", s.none)
		return
	}
	h.d.say("ha.signin gives a made-up token for %s, good for %v", s.url, s.lasts)
}
