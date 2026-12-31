//go:build reverbox

package streaming

// The Reverbox edition has no Spotify Connect receiver of its own (it comes as an add-on): nothing is
// started, and a login saved by a build with it is left where it is.

import (
	"context"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// queued is how many bytes wait in a pipe.
func queued(f *os.File) int {
	rc, err := f.SyscallConn()
	if err != nil {
		return 0
	}
	n := 0
	_ = rc.Control(func(fd uintptr) { n, _ = unix.IoctlGetInt(int(fd), unix.TIOCINQ) })
	return n
}

// SpotifyBuilt is off: there is no switch, no card field and nothing to start.
const SpotifyBuilt = false

// forgetSpotify leaves a login saved by a build with the receiver where it is. A reset for someone else
// still deletes it (feature/firstrun).
func forgetSpotify() {}

func runSpotifyReceiver(context.Context, string) {}

var spotifyRefusal struct {
	sync.Mutex
	at time.Time
}

// SpotifyRefusedAt is when Spotify last refused a song: never, with no receiver to hear it from.
func SpotifyRefusedAt() time.Time {
	spotifyRefusal.Lock()
	defer spotifyRefusal.Unlock()
	return spotifyRefusal.at
}

// SetSpotifyRefusedAtForTests sets it, for the setup page's tests.
func SetSpotifyRefusedAtForTests(at time.Time) (restore func()) {
	spotifyRefusal.Lock()
	defer spotifyRefusal.Unlock()
	was := spotifyRefusal.at
	spotifyRefusal.at = at
	return func() {
		spotifyRefusal.Lock()
		defer spotifyRefusal.Unlock()
		spotifyRefusal.at = was
	}
}
