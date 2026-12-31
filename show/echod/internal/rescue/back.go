//go:build linux

package rescue

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A rescue system TECHO5 asked for because it had no Wi-Fi (ReasonNoWiFi) goes back by itself once it is on a
// network it knows. A router that was off for a while must not leave the device here. One that came by hand, or
// after failed starts, never does.
//
// Should TECHO5 be back here soon after, the return did not help, and this system waits longer before the next
// one, up to an hour: the count of returns in a row is kept on userdata, and TECHO5 removes it once it has been
// on a network for a while (feature/rescuewatch). Where the count cannot be written it waits the hour, and where
// a network a person gave could not be kept it stays: TECHO5 would not be on it. A network a person just gave
// is otherwise a new chance, without a wait.
//
// The restart is the one the page's button does: every count starts over and both systems stay as they are.

const (
	retryFor     = 5 * time.Minute // how long the device's own network stays without anybody before the known ones are tried
	settleFor    = 30 * time.Second
	firstPause   = 5 * time.Minute
	longestPause = time.Hour
)

// returnPause is how long after its start this system waits at the least before it goes back, after n returns
// in a row that did not help.
func returnPause(n int) time.Duration {
	if n <= 0 {
		return 0
	}
	if n > 10 {
		return longestPause
	}
	return min(firstPause<<(n-1), longestPause)
}

// returnCount is how many returns in a row did not help.
func returnCount(p Paths) int {
	n, err := strconv.Atoi(strings.TrimSpace(firstLine(filepath.Join(p.Data, dataReturns))))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// goBack restarts into TECHO5 once the device is on a network again, until ctx ends.
func (s *Server) goBack(ctx context.Context) {
	started := s.now()
	n := returnCount(s.Guard.p)
	var on time.Time    // since when it has been on a network
	unwritable := false // the count of returns cannot be written, so nothing else slows them down
	for ctx.Err() == nil {
		sleep(ctx, s.Conn.Poll)
		st := s.Conn.Status()
		if st.State != NetHome {
			on = time.Time{}
			continue
		}
		now := s.now()
		if on.IsZero() {
			on = now
		}
		before := n
		if st.Given {
			before = 0
		}
		pause := returnPause(before)
		if unwritable {
			pause = longestPause
		}
		if st.Unsaved || now.Sub(on) < settleFor || now.Sub(started) < pause || s.inUse(st.Given) {
			continue
		}
		// Written first: should the power go now, the count is the higher one.
		if err := s.Guard.PutReturnCount(before + 1); err != nil {
			if !unwritable {
				slog.Warn("rescue: the returns cannot be counted", "err", err)
				unwritable = true
			}
			if now.Sub(started) < longestPause {
				continue
			}
		}
		slog.Info("rescue: on a known network again, going back", "returns", before+1)
		if err := s.Restart(); err != nil {
			slog.Warn("rescue: the device could not go back", "err", err)
			sleep(ctx, firstPause)
			continue
		}
		return
	}
}

// inUse is whether going back would take the page away from somebody: something is running, or a browser was
// approved and still is. A person who has just given a network wants the device back, so that does not count.
func (s *Server) inUse(given bool) bool {
	if s.running() != "" {
		return true
	}
	if given {
		return false
	}
	s.smu.Lock()
	defer s.smu.Unlock()
	now := s.now()
	for _, x := range s.sessions {
		if x.approved(now) {
			return true
		}
	}
	return false
}
