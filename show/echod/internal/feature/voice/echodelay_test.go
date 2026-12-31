package voice

import (
	"context"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// The levels of the made-up audio of a tablet, each its own so that what was sent can be told apart.
const (
	tabletWord    = 3000
	tabletRequest = 2000
	tabletSound   = 2500 // what the canceller leaves of the wake sound: louder than the person
	tabletQuiet   = 10
)

// The package's other tests are timed by the sounds alone, whatever the build: a panel's own answer,
// that nothing has been measured, would have them all wait the longest delay.
func init() { echoMeasured = func() (time.Duration, bool) { return 0, true } }

// The delays between the speaker and the microphones that are tried: none, a small one, and a
// tablet's measured 950 ms.
var tabletDelays = []time.Duration{0, 200 * time.Millisecond, 950 * time.Millisecond}

// echoIs has the microphones hear the speaker delay late, measured or not yet, for one test.
func echoIs(t *testing.T, delay time.Duration, measured bool) {
	t.Helper()
	was := echoMeasured
	echoMeasured = func() (time.Duration, bool) { return delay, measured }
	t.Cleanup(func() { echoMeasured = was })
}

func tabletLevel(d time.Duration, v int16) []int16 { return slices.Repeat([]int16{v}, samplesIn(d)) }

// heardAfter is what the microphones have from the moment a wake sound of length is queued, delay late:
// quiet until the sound arrives, what is left of it, and then what follows.
func heardAfter(delay, length time.Duration, after ...[]int16) []int16 {
	start := max(delay, speaker.Get().Latency()+captureLag)
	return slices.Concat(append([][]int16{tabletLevel(start, tabletQuiet), tabletLevel(length, tabletSound)}, after...)...)
}

// tabletKept is a backend that keeps the samples it is sent.
type tabletKept struct {
	sink
	all []int16
}

func (k *tabletKept) Audio(f []byte) error {
	for i := 0; i+1 < len(f); i += 2 {
		k.all = append(k.all, int16(binary.LittleEndian.Uint16(f[i:])))
	}
	return nil
}

// tabletTurn pumps live through a turn a wake word opened, whose sound plays as it opens, the clock
// running with the audio. It returns what was sent, and how far into live the device heard the end of
// speech, zero where it did not.
func tabletTurn(t *testing.T, cancel bool, live []int16) (sent []int16, ended time.Duration) {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Wake(0).Tone(config.ToneHA); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Microphone().Cancel(cancel); err != nil {
		t.Fatal(err)
	}
	var at atomic.Int64
	t0 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	wasClock := clock
	clock = func() time.Time { return t0.Add(time.Duration(at.Load())) }
	defer func() { clock = wasClock }()

	c := &conversation{source: mic.New(), out: make(chan func() error, 8192), events: make(chan event, 64)}
	be := &tabletKept{}
	in := make(chan []int16)
	done := make(chan struct{})
	pre := slices.Concat(tabletLevel(time.Second, tabletWord), tabletLevel(50*time.Millisecond, tabletQuiet))
	go func() {
		defer close(done)
		c.pumpAudio(context.Background(), be, 0, false, false, holdsForTone(0, false), "turn", -1, 0, 0, pre, 0, nil, false, in)
	}()
	var fed time.Duration
	noticed := func() {
		for len(c.events) > 0 {
			if (<-c.events).kind == evSpokeEnd && ended == 0 {
				ended = fed
			}
		}
	}
	for f := range slices.Chunk(live, mic.FrameSamples) {
		fed += durationOf(len(f))
		at.Store(int64(fed))
		in <- f
		noticed()
	}
	close(in)
	<-done
	noticed()
	for len(c.out) > 0 {
		_ = (<-c.out)()
	}
	return be.all, ended
}

func howMany(s []int16, v int16) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

// The wake sound a tablet hears late is not taken for the request: the turn waits for what the person
// says, whether it comes at once after the sound or after a pause, and sends all of it.
func TestALateEchoOfTheWakeSoundDoesNotEndTheTurn(t *testing.T) {
	length := speaker.Audible(speaker.WakeTone(config.ToneHA), true)
	request := tabletLevel(time.Second, tabletRequest)
	for _, delay := range tabletDelays {
		t.Run(fmt.Sprint(delay), func(t *testing.T) {
			echoIs(t, delay, true)
			if _, ended := tabletTurn(t, true, heardAfter(delay, length, tabletLevel(1500*time.Millisecond, tabletQuiet))); ended != 0 {
				t.Errorf("the sound alone ended the turn after %v", ended)
			}
			for name, pause := range map[string]time.Duration{"at once": 100 * time.Millisecond, "after a pause": 1500 * time.Millisecond} {
				upTo := heardAfter(delay, length, tabletLevel(pause, tabletQuiet), request)
				sent, ended := tabletTurn(t, true, slices.Concat(upTo, tabletLevel(4*time.Second, tabletQuiet)))
				if ended == 0 || ended < durationOf(len(upTo)) {
					t.Errorf("%s: the end of speech was heard %v in, the request ends %v in", name, ended, durationOf(len(upTo)))
				}
				if n := howMany(sent, tabletRequest); n != len(request) {
					t.Errorf("%s: sent %d samples of the request, want %d", name, n, len(request))
				}
			}
		})
	}
}

// Until a delay has been measured the longest is assumed for the end of speech, which costs no words.
func TestAnUnmeasuredDelayIsTakenForTheLongest(t *testing.T) {
	length := speaker.Audible(speaker.WakeTone(config.ToneHA), true)
	echoIs(t, time.Second, false)
	if _, ended := tabletTurn(t, true, heardAfter(950*time.Millisecond, length, tabletLevel(1500*time.Millisecond, tabletQuiet))); ended != 0 {
		t.Errorf("the sound alone ended the turn after %v", ended)
	}
}

// Without the echo canceller the microphones are kept from the sound until a late tablet has heard it
// out, and what is said after it is sent. With nothing measured they are kept from it no longer than
// before: a longer wait would cost the first words.
func TestALateEchoIsKeptOutWithoutTheCanceller(t *testing.T) {
	length := speaker.Audible(speaker.WakeTone(config.ToneHA), true)
	request := tabletLevel(time.Second, tabletRequest)
	for _, delay := range tabletDelays {
		t.Run(fmt.Sprint(delay), func(t *testing.T) {
			echoIs(t, delay, true)
			sent, _ := tabletTurn(t, false, heardAfter(delay, length, tabletLevel(200*time.Millisecond, tabletQuiet), request))
			if n := howMany(sent, tabletSound); n != 0 {
				t.Errorf("%d ms of the wake sound was sent", n*1000/mic.Rate)
			}
			if n := howMany(sent, tabletRequest); n != len(request) {
				t.Errorf("sent %d samples of the request, want %d", n, len(request))
			}
		})
	}
	t.Run("unmeasured", func(t *testing.T) {
		echoIs(t, time.Second, false)
		sent, _ := tabletTurn(t, false, heardAfter(0, length, tabletLevel(200*time.Millisecond, tabletQuiet), request))
		if n := howMany(sent, tabletRequest); n != len(request) {
			t.Errorf("sent %d samples of the request, want %d", n, len(request))
		}
	})
}

// The turn that listens again after a reply reaches back only to where a late tablet had heard the
// reply out: further would send the device's own words as the answer.
func TestTheFollowUpHistoryStopsShortOfALateReply(t *testing.T) {
	const sinceEnd = 1200 * time.Millisecond
	for _, delay := range tabletDelays {
		t.Run(fmt.Sprint(delay), func(t *testing.T) {
			c, _, _ := followUpRig(t, config.DeliveryStream, config.ToneNone, false, true)
			c.handle(event{kind: evCancel})
			streams.Wait()
			echoIs(t, delay, true)
			t0 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
			c.now = func() time.Time { return t0 }
			var reach time.Duration
			c.listen = func(_ string, d time.Duration) (<-chan []int16, []int16, func()) {
				reach = d
				ch := make(chan []int16)
				close(ch)
				return ch, nil, func() {}
			}
			if !c.start(nextTurn{slot: 0, followUp: true, replyEnd: t0.Add(-sinceEnd)}) {
				t.Fatal("follow-up turn did not start")
			}
			streams.Wait()
			if late := max(delay, speaker.DefaultLatency); reach > sinceEnd-late {
				t.Errorf("history reaches %v back, the reply was still heard until %v ago", reach, sinceEnd-late)
			}
			if reach == 0 {
				t.Error("no history at all, the answer's first words are lost")
			}
		})
	}
}
