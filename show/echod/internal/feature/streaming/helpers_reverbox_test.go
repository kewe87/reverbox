//go:build reverbox

package streaming

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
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
