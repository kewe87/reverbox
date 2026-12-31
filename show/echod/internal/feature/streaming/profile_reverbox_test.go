//go:build reverbox

package streaming

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// A Spotify Connect saved on, by a build that carried it or a settings file, asks for nothing and
// reports nothing.
func TestSavedSpotifyIsNotStarted(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Streaming().Spotify(true); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })

	dropped, drop := 0, dropSpotifyLogin
	dropSpotifyLogin = func() { dropped++ }
	t.Cleanup(func() { dropSpotifyLogin = drop })

	f := &Feature{}
	f.settle(context.Background())
	if f.wanted.spotify || strings.Contains(log.String(), "librespot") {
		t.Errorf("wanted %+v, log %q", f.wanted, log.String())
	}
	// The switch is still on, so the login stays for the way back.
	if dropped != 0 || !config.Get().Streaming.Spotify {
		t.Errorf("login dropped %d times, switch %v", dropped, config.Get().Streaming.Spotify)
	}
}
