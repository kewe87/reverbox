//go:build panel

package mic

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/loopback"
)

// lineRig reads a recording 20 ms at a time beside a speaker whose writing a test steers.
type lineRig struct {
	t    *testing.T
	c    *socketCapture
	app  *appBytes
	p    []byte
	said bytes.Buffer
}

const lineFrames = 320 // 20 ms

func newLineRig(t *testing.T) *lineRig {
	r := &lineRig{t: t, app: &appBytes{}, p: make([]byte, lineFrames*Channels*Bits/8)}
	r.c = &socketCapture{conn: r.app}
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&r.said, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	return r
}

// read has 20 ms of sound arrive while the speaker writes played samples.
func (r *lineRig) read(played int) {
	r.t.Helper()
	r.app.r.Reset(bytes.Repeat([]byte{1}, lineFrames*2))
	loopback.Played.Write(make([]int16, played))
	if _, err := r.c.Read(r.p); err != nil {
		r.t.Fatal(err)
	}
}

// off is how far, in samples, the reference is from where the writer now says it belongs.
func (r *lineRig) off() int64 {
	return abs64(int64(loopback.Played.Written()) - (r.c.read - lineFrames) - r.c.lag - r.c.offset)
}

func (r *lineRig) messages() int { return strings.Count(r.said.String(), "lined up again") }

// near is how far off the reference may stay: what the canceller's filter still reaches.
const near = Rate / 32

// The first view of the writer is one instant, and may be off: here the speaker had just taken a burst.
// The reference is brought to where it belongs without a word.
func TestAFirstViewThatWasOffIsCorrected(t *testing.T) {
	r := newLineRig(t)
	loopback.Played.Write(make([]int16, Rate/10)) // 100 ms ahead for a moment
	r.read(lineFrames)
	for range 5 {
		r.read(0) // and takes nothing until it is level again
	}
	for range 200 {
		r.read(lineFrames)
	}
	if off := r.off(); off > near || r.messages() != 0 {
		t.Errorf("%d ms off, %d messages", off*1000/Rate, r.messages())
	}
}

// While a recording is new the writer and the microphone are still settling (seen on a tablet: the
// reference 125 ms behind after 5, 12 and 27 s). That is followed closely, not let run to 125 ms.
func TestASettlingWriterIsFollowedQuietly(t *testing.T) {
	r := newLineRig(t)
	for range 100 {
		r.read(lineFrames)
	}
	var most int64
	for _, part := range []struct{ reads, short int }{{250, 8}, {350, 6}, {750, 3}, {500, 0}} {
		for range part.reads {
			r.read(lineFrames - part.short)
			most = max(most, r.off())
		}
	}
	if most > 2*near || r.off() > near || r.messages() != 0 {
		t.Errorf("at most %d ms off, %d ms at the end, %d messages",
			most*1000/Rate, r.off()*1000/Rate, r.messages())
	}
}

// Long into a recording the speaker stalls for 200 ms. The reference moves all the way, not to where
// the average happened to be when the drift was first seen to be too much.
func TestALineUpAfterAStallLandsOnIt(t *testing.T) {
	r := newLineRig(t)
	for range 2000 {
		r.read(lineFrames)
	}
	for range 10 {
		r.read(0)
	}
	for range 500 {
		r.read(lineFrames)
	}
	if off := r.off(); off > near || r.messages() != 1 {
		t.Errorf("%d ms off, %d messages", off*1000/Rate, r.messages())
	}
}
