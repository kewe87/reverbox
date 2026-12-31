//go:build reverbox

package streaming

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// What other tests here take from streaming_test.go, which the edition does not build: its tests are of
// the Spotify receiver as well.

// item is one of shairport-sync's metadata items.
func item(typ, code, data string) string {
	return fmt.Sprintf("<item><type>%s</type><code>%s</code><length>%d</length>\n<data encoding=\"base64\">\n%s</data></item>\n",
		hex.EncodeToString([]byte(typ)), hex.EncodeToString([]byte(code)), len(data), base64.StdEncoding.EncodeToString([]byte(data)))
}

// rawItem is an item with its data written as given: base64 as it came, damaged or not.
func rawItem(typ, code, b64 string) string {
	return fmt.Sprintf("<item><type>%s</type><code>%s</code><length>%d</length>\n<data encoding=\"base64\">\n%s</data></item>\n",
		hex.EncodeToString([]byte(typ)), hex.EncodeToString([]byte(code)), len(b64), b64)
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}

// A Spotify Connect saved on, by a build that carried it or a settings file, asks for nothing, reports
// nothing and stays saved.
func TestSavedSpotifyIsNotStarted(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Streaming().Spotify(true); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })

	f := &Feature{}
	f.settle(context.Background())
	if f.wanted.spotify || strings.Contains(log.String(), "librespot") {
		t.Errorf("wanted %+v, log %q", f.wanted, log.String())
	}
	if !config.Get().Streaming.Spotify {
		t.Error("the saved switch was changed")
	}
}
