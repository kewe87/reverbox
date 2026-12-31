//go:build panel

package mic

import (
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/loopback"
)

// The delay is told as the longest there is until something played has measured it, and as measured
// from then on.
func TestEchoDelayIsWhatWasMeasured(t *testing.T) {
	was := lagPath
	lagPath = filepath.Join(t.TempDir(), "echo-delay")
	defer func() { lagPath = was; measuredLag.Store(0) }()
	measuredLag.Store(0)
	if d, ok := EchoDelay(); ok || d != time.Second {
		t.Fatalf("unmeasured: %v, %v; want 1s, false", d, ok)
	}

	// Loudness that changes block by block, and the microphone hearing it 950 ms later.
	const delay = 950 * Rate / 1000 / envBlock * envBlock
	r := rand.New(rand.NewSource(1))
	played := make([]int16, envWindow*envBlock+2*maxLag*envBlock)
	for b := 0; b < len(played); b += envBlock {
		loud := int16(200 + r.Intn(8000))
		for i := range played[b : b+envBlock] {
			played[b+i] = loud
		}
	}
	from := int64(loopback.Played.Written())
	loopback.Played.Write(played)

	c := &socketCapture{offset: from + maxLag*envBlock}
	for b := range envWindow {
		c.env = append(c.env, float64(played[maxLag*envBlock+b*envBlock-delay]))
	}
	c.measure()
	d, ok := EchoDelay()
	if want := time.Duration(delay-lead) * time.Second / Rate; !ok || d != want {
		t.Fatalf("measured: %v, %v; want %v", d, ok, want)
	}
}
