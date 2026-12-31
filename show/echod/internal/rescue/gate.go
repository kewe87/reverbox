//go:build linux

package rescue

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"
)

// Who may use the page. There is no password: whoever was waiting on the page when the button on the device was
// pressed is let in, for approvedFor. A browser waits by loading the page again and again with the cookie it
// was given. With two or more waiting none is let in, since nothing says which of them is at the device. While
// one is approved, no press lets another in: whoever got there first, by somebody else's press, keeps it until
// the approval ends, and nobody takes over an approval that runs.
//
// The approval hangs on that cookie, not on an address. The page goes over plain http, on the device's own
// network over an open one: whoever can listen in there can take a session over while it is approved. What the
// session can do is limited by what Actions takes on, and the Wi-Fi password is sealed (seal.go).

const (
	approvedFor = 15 * time.Minute
	waitingFor  = 10 * time.Second // how long after its last load a browser counts as waiting
	forgetAfter = 2 * time.Minute  // a session that is not approved and not seen for this long is dropped
	maxSessions = 32

	buttonRetry = 5 * time.Second // between two looks for the button where there was none
)

type session struct {
	token string // goes with every change, in the form
	net   netID  // the way it was made, and the only one it is good for

	made, seen time.Time
	since      time.Time // since when it has been waiting, zero while its browser has not come back with the cookie
	until      time.Time // approved until
	seal       *sealKey  // for what its browser sends sealed
}

func (x *session) approved(now time.Time) bool { return now.Before(x.until) }

func (x *session) waits(now time.Time) bool {
	return !x.since.IsZero() && !x.approved(now) && now.Sub(x.seen) <= waitingFor
}

// Press is the button on the device, or whatever stands for it: held is how long it was down. It approves the
// one browser session that was waiting already when it went down, unless one is approved, and says whether it
// did.
func (s *Server) Press(held time.Duration) bool {
	s.smu.Lock()
	defer s.smu.Unlock()
	now := s.now()
	down := now.Add(-held)
	if s.keyTook(down) {
		return false
	}
	if s.approvedNow(now) {
		slog.Info("rescue: the button was pressed while a browser is approved: no other is let in")
		return false
	}
	var waiting []*session
	for _, x := range s.sessions {
		if x.waits(now) && (x.net == 0 || x.net == s.own) {
			waiting = append(waiting, x)
		}
	}
	switch {
	case len(waiting) == 0:
		slog.Info("rescue: the button was pressed, and nobody is waiting on the page")
		return false
	case len(waiting) > 1:
		slog.Warn("rescue: the button was pressed, and more than one browser is waiting: none is approved", "waiting", len(waiting))
		return false
	case !waiting[0].since.Before(down):
		slog.Info("rescue: the button was down before the browser was waiting")
		return false
	}
	waiting[0].until = now.Add(approvedFor)
	s.Ring.Flash()
	slog.Info("rescue: the button approved a browser", "for", approvedFor)
	return true
}

// approvedNow is whether a browser is approved on the way the page is reached now, and so can still use it: one
// from a network the device was on is nothing while it has its own open, nor the other way round. With s.smu
// held.
func (s *Server) approvedNow(now time.Time) bool {
	for _, x := range s.sessions {
		if x.approved(now) && x.net == s.own {
			return true
		}
	}
	return false
}

// taken is whether the button lets nobody else in just now.
func (s *Server) taken() bool {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.approvedNow(s.now())
}

// endApprovals is for a device that went to another network: whoever was approved may not find it there, and
// must not be in the way of the press that lets them in again.
func (s *Server) endApprovals() {
	s.smu.Lock()
	defer s.smu.Unlock()
	for _, x := range s.sessions {
		x.until = time.Time{}
	}
}

// used is whether somebody is at the page: a browser is approved, or one came to it in the last approvedFor. A
// page that only goes on loading itself counts from when it was opened, so a forgotten one holds nothing up.
func (s *Server) used() bool {
	s.smu.Lock()
	defer s.smu.Unlock()
	now := s.now()
	return s.approvedNow(now) || !s.opened.IsZero() && now.Sub(s.opened) < approvedFor
}

// waitingCount is how many browsers wait for the button.
func (s *Server) waitingCount() int {
	s.smu.Lock()
	defer s.smu.Unlock()
	now, n := s.now(), 0
	for _, x := range s.sessions {
		if x.waits(now) {
			n++
		}
	}
	return n
}

// sessionOf is the request's session if the button approved it, or nil. One from the device's own network is
// good there and only while that network is open, and none from elsewhere is good on it.
func (s *Server) sessionOf(r *http.Request) *session {
	s.smu.Lock()
	defer s.smu.Unlock()
	if x := s.find(r); x != nil && x.approved(s.now()) {
		x.seen = s.now()
		return x
	}
	return nil
}

// find is the session of a request's cookie, if it is good for the way the request came. With s.smu held.
func (s *Server) find(r *http.Request) *session {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	x := s.sessions[c.Value]
	if x == nil || x.net != netOf(r) || x.net != 0 && x.net != s.own {
		return nil
	}
	return x
}

// visit notes that a browser loaded the page, and gives its session, a new one for a browser without one. nil
// when the request came by the device's own network and that has just closed.
func (s *Server) visit(w http.ResponseWriter, r *http.Request) *session {
	s.smu.Lock()
	defer s.smu.Unlock()
	now := s.now()
	for k, x := range s.sessions {
		if !x.approved(now) && now.Sub(x.seen) > forgetAfter {
			delete(s.sessions, k)
		}
	}
	if x := s.find(r); x != nil {
		if x.since.IsZero() || now.Sub(x.seen) > waitingFor {
			x.since, s.opened = now, now
		}
		x.seen = now
		return x
	}
	id, x := rand.Text(), &session{token: rand.Text(), net: netOf(r), made: now, seen: now}
	if x.net != 0 && x.net != s.own {
		return nil
	}
	if len(s.sessions) >= maxSessions {
		s.evict()
	}
	s.sessions[id] = x
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return x
}

// evict makes room: first the oldest of those that never came back with the cookie, a phone's look for the
// internet for one, then the one seen least lately. An approved one stays. With s.smu held.
func (s *Server) evict() {
	now := s.now()
	worst, bare := "", false
	for k, x := range s.sessions {
		if x.approved(now) {
			continue
		}
		b := x.since.IsZero()
		if worst == "" || b && !bare || b == bare && x.seen.Before(s.sessions[worst].seen) {
			worst, bare = k, b
		}
	}
	delete(s.sessions, worst)
}

// logout ends a session's approval.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.smu.Lock()
	if c, err := r.Cookie(cookieName); err == nil {
		delete(s.sessions, c.Value)
	}
	s.smu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	home(w, r)
}

// watchButton approves by the button until ctx ends.
func (s *Server) watchButton(ctx context.Context) {
	for ctx.Err() == nil {
		presses, err := s.Button.Presses(ctx)
		s.smu.Lock()
		if err != nil && !s.noButton {
			slog.Error("rescue: the button cannot be read, so the page cannot be used", "err", err)
		}
		s.noButton = err != nil
		s.smu.Unlock()
		if err == nil {
			for held := range presses {
				s.pressed(held)
			}
		}
		sleep(ctx, buttonRetry)
	}
}

func (s *Server) buttonMissing() bool {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.noButton
}
