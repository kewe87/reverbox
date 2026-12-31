package voice

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// recognizer stands in for a Wyoming speech-to-text server: it takes an utterance and answers with
// what it was told to, or never, or hangs up.
type recognizer struct {
	addr string
	// asked counts utterances sent, described askings of what is offered, and chunks audio pieces.
	asked, described, chunks atomic.Int32
}

// speaking is what a stand-in offers beside recognizing: the voice it lists ("" for no speech at all),
// and how its synthesis goes: "", "breaks" (hangs up before any audio), "silent" or "cut" (hangs up
// after some), and hold, which the audio waits for.
type speaking struct {
	voice, how string
	hold       chan struct{}
	said       chan string
}

func newRecognizer(t *testing.T, heard string, silent, hangUp bool, tts ...speaking) *recognizer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	r := &recognizer{addr: ln.Addr().String()}
	var sp speaking
	if len(tts) > 0 {
		sp = tts[0]
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				in := bufio.NewReader(conn)
				for {
					line, err := in.ReadBytes('\n')
					if err != nil {
						return
					}
					var h struct {
						Type    string `json:"type"`
						Data    int    `json:"data_length"`
						Payload int    `json:"payload_length"`
					}
					if json.Unmarshal(line, &h) != nil {
						return
					}
					body := make([]byte, h.Data+h.Payload)
					if _, err := io.ReadFull(in, body); err != nil {
						return
					}
					switch h.Type {
					case "describe":
						r.described.Add(1)
						info := `{"asr":[]}`
						if sp.voice != "" {
							info = fmt.Sprintf(`{"tts":[{"voices":[{"name":%q,"languages":["en_US"],"installed":true}]}]}`, sp.voice)
						}
						fmt.Fprintf(conn, `{"type":"info","data":%s}`+"\n", info)
					case "synthesize":
						var req struct{ Text string }
						_ = json.Unmarshal(body, &req)
						if sp.said != nil {
							sp.said <- req.Text
						}
						switch sp.how {
						case "breaks":
							return
						case "silent":
							continue
						}
						if sp.hold != nil {
							<-sp.hold
						}
						format := `{"rate":16000,"width":2,"channels":1}`
						fmt.Fprintf(conn, `{"type":"audio-start","data":%s}`+"\n", format)
						fmt.Fprintf(conn, `{"type":"audio-chunk","data":%s,"payload_length":3200}`+"\n", format)
						_, _ = conn.Write(make([]byte, 3200))
						if sp.how == "cut" {
							return
						}
						fmt.Fprint(conn, `{"type":"audio-stop"}`+"\n")
					case "transcribe":
						r.asked.Add(1)
					case "audio-chunk":
						r.chunks.Add(1)
					case "audio-stop":
						if hangUp {
							return
						}
						if !silent {
							fmt.Fprintf(conn, `{"type":"transcript","data":{"text":%q}}`+"\n", heard)
						}
					}
				}
			}()
		}
	}()
	return r
}

type understands struct {
	addr, say string
	acted     []string
	tones     int
}

func (u *understands) Recognizer() (string, string, bool) { return u.addr, "en", u.addr != "" }
func (u *understands) Act(heard, _ string) (string, func()) {
	u.acted = append(u.acted, heard)
	return u.say, func() { u.tones++ }
}

type offlineRig struct {
	*awayRig
	u      *understands
	frames chan []int16
}

func newOfflineRig(t *testing.T, addr string) *offlineRig {
	t.Helper()
	r := &offlineRig{awayRig: newAwayRig(t), u: &understands{addr: addr}, frames: make(chan []int16)}
	was := offlineHandler
	SetOffline(r.u)
	t.Cleanup(func() { offlineHandler = was })
	r.listen = func(string, time.Duration) (<-chan []int16, []int16, func()) {
		return r.frames, make([]int16, 16000), func() {}
	}
	return r
}

// spoke ends the speaker's sentence, and sends what the turn queued.
func (r *offlineRig) spoke() {
	r.t.Helper()
	// A frame taken says the history is queued: the pump is at the live audio.
	select {
	case r.frames <- make([]int16, 320):
	case <-time.After(5 * time.Second):
		r.t.Fatal("the turn is not listening")
	}
	r.handle(event{kind: evSpokeEnd, text: r.turn.ID()})
	r.flush()
}

// answered waits for the recognizer's answer and handles it.
func (r *offlineRig) answered() event {
	r.t.Helper()
	for {
		select {
		case e := <-r.events:
			r.handle(e)
			if e.kind == evOffline {
				r.flush()
				return e
			}
		case <-time.After(5 * time.Second):
			r.t.Fatal("no answer from the recognizer")
		}
	}
}

func TestATurnWithoutHomeAssistantGoesToTheRecognizer(t *testing.T) {
	stt := newRecognizer(t, "set a timer for 10 minutes", false, false)
	r := newOfflineRig(t, stt.addr)
	haStarts := 0
	r.ha.start = func(string) error { haStarts++; return nil }
	r.at = r.at.Add(time.Hour)
	r.wake()
	if r.phase != phaseListening || !r.hasOffline() {
		t.Fatalf("phase %s, offline %v", r.phase, r.hasOffline())
	}
	// Home Assistant back in the middle of the sentence, with its pipeline saying things: the turn is
	// still the device's, and there is one reaction.
	r.ready = true
	r.homeListens(true)
	r.handle(event{kind: evHeard, text: "set a timer for 10 minutes"})
	r.handle(event{kind: evError, code: "stt-failed"})
	r.handle(event{kind: evRunEnd})
	if r.phase != phaseListening {
		t.Fatalf("phase %s after home assistant's events", r.phase)
	}
	r.spoke()
	if r.phase != phaseThinking {
		t.Fatalf("phase %s, want thinking", r.phase)
	}
	e := r.answered()
	r.handle(e) // a second time is nothing
	if len(r.u.acted) != 1 || r.u.acted[0] != "set a timer for 10 minutes" || r.phase != phaseIdle {
		t.Errorf("acted %q, phase %s", r.u.acted, r.phase)
	}
	if haStarts != 0 || stt.asked.Load() != 1 || stt.chunks.Load() == 0 {
		t.Errorf("home assistant started %d, recognizer asked %d with %d chunks", haStarts, stt.asked.Load(), stt.chunks.Load())
	}
	if len(r.said) != 0 || len(r.windows) != 0 || r.shown.Heard != "" {
		t.Errorf("away help %d %v, words on the screen %q", len(r.said), r.windows, r.shown.Heard)
	}
}

func TestWithNoRecognizerSetNothingChanges(t *testing.T) {
	r := newOfflineRig(t, "")
	r.at = r.at.Add(time.Hour)
	r.wake()
	if r.phase != phaseIdle || len(r.said) != 1 || len(r.windows) != 1 || len(r.u.acted) != 0 {
		t.Errorf("phase %s, said %d, windows %v, acted %q", r.phase, len(r.said), r.windows, r.u.acted)
	}
}

func TestWithHomeAssistantThereTheRecognizerIsNotAsked(t *testing.T) {
	stt := newRecognizer(t, "stop", false, false)
	r := newOfflineRig(t, stt.addr)
	r.ready = true
	r.homeListens(true)
	r.ha.start = func(string) error { return nil }
	r.ha.stop = func() error { return nil }
	r.wake()
	if r.phase != phaseListening || r.hasOffline() {
		t.Fatalf("phase %s, offline %v", r.phase, r.hasOffline())
	}
	r.spoke()
	streams.Wait()
	r.later(time.Hour)
	if stt.asked.Load() != 0 || stt.described.Load() != 0 || len(r.u.acted) != 0 {
		t.Errorf("asked %d, described %d, acted %q", stt.asked.Load(), stt.described.Load(), r.u.acted)
	}
}

// A recognizer that is not there, that says nothing, or that hangs up ends the turn with the failure,
// in bounded time, and nothing is done.
func TestARecognizerThatDoesNotAnswerEndsTheTurn(t *testing.T) {
	was := offlineWait
	offlineWait = 300 * time.Millisecond
	t.Cleanup(func() { offlineWait = was })
	gone, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = gone.Close()
	for name, addr := range map[string]string{
		"not there": gone.Addr().String(),
		"silent":    newRecognizer(t, "", true, false).addr,
		"hangs up":  newRecognizer(t, "", false, true).addr,
	} {
		t.Run(name, func(t *testing.T) {
			r := newOfflineRig(t, addr)
			r.wake()
			r.spoke()
			if e := r.answered(); e.err == nil {
				t.Error("no error")
			}
			if r.phase != phaseIdle || len(r.u.acted) != 0 {
				t.Errorf("phase %s, acted %q", r.phase, r.u.acted)
			}
		})
	}
}

// A turn given up on takes no late answer.
func TestACanceledTurnDoesNothing(t *testing.T) {
	stt := newRecognizer(t, "stop", false, false)
	r := newOfflineRig(t, stt.addr)
	r.wake()
	old := r.be.(*offlineTurn)
	r.spoke()
	r.handle(event{kind: evCancel})
	r.flush()
	r.wake()
	r.spoke()
	r.handle(event{kind: evOffline, offline: old, text: "stop"})
	if len(r.u.acted) != 0 || r.phase != phaseThinking {
		t.Errorf("acted %q, phase %s", r.u.acted, r.phase)
	}
}

// The listening limit, where the end of speech is never heard, writes down what there is.
func TestTheListeningLimitAsksTheRecognizer(t *testing.T) {
	stt := newRecognizer(t, "stop", false, false)
	r := newOfflineRig(t, stt.addr)
	r.wake()
	r.handle(event{kind: evTimeout})
	r.flush()
	r.answered()
	if len(r.u.acted) != 1 {
		t.Errorf("acted %q", r.u.acted)
	}
}

// With several devices in a room, one with a recognizer can still take a wake word while Home
// Assistant is away (feature/nearest).
func TestCanAnswerWithARecognizer(t *testing.T) {
	r := newOfflineRig(t, "127.0.0.1:1")
	_ = config.Get()
	if _, _, ok := offlineRecognizer(); !ok {
		t.Fatal("no recognizer")
	}
	r.u.addr = ""
	if _, _, ok := offlineRecognizer(); ok {
		t.Fatal("a recognizer with none set")
	}
}

// until handles what arrives until the turn is over, and counts the replies that began.
func (r *offlineRig) until(idle func() bool) (kinds map[eventKind]int) {
	r.t.Helper()
	kinds = map[eventKind]int{}
	deadline := time.After(10 * time.Second)
	for !idle() {
		select {
		case e := <-r.events:
			r.handle(e)
			kinds[e.kind]++
			r.flush()
		case <-deadline:
			r.t.Fatalf("still %s after %v", r.phase, kinds)
		}
	}
	return kinds
}

func (r *offlineRig) ask() {
	r.t.Helper()
	r.wake()
	r.spoke()
	r.answered()
}

func over(r *offlineRig) func() bool { return func() bool { return r.phase == phaseIdle } }

func TestTheAnswerIsSpokenByAServiceThatSpeaks(t *testing.T) {
	said := make(chan string, 4)
	stt := newRecognizer(t, "set a timer for 10 minutes", false, false, speaking{voice: "en_US-x", said: said})
	r := newOfflineRig(t, stt.addr)
	r.u.say = "Timer for ten minutes."
	r.ask()
	kinds := r.until(over(r))
	if got := <-said; got != r.u.say {
		t.Errorf("asked to say %q", got)
	}
	if kinds[evStreamAudio] == 0 || kinds[evStreamEnd] != 1 || kinds[evPlayed] != 1 || r.u.tones != 0 {
		t.Errorf("events %v, tones %d", kinds, r.u.tones)
	}
	if r.pending != nil || r.shown.Reply != "" || r.shown.Heard != "" {
		t.Errorf("pending %v, on the screen %q %q", r.pending, r.shown.Heard, r.shown.Reply)
	}
}

// No speech offered, speech that breaks off or never comes: the tone answers, once, and the turn ends.
func TestWithoutSpeechTheToneAnswers(t *testing.T) {
	was := speakWait
	speakWait = 300 * time.Millisecond
	t.Cleanup(func() { speakWait = was })
	for name, sp := range map[string]speaking{
		"no tts": {},
		"breaks": {voice: "en_US-x", how: "breaks"},
		"silent": {voice: "en_US-x", how: "silent"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOfflineRig(t, newRecognizer(t, "stop", false, false, sp).addr)
			r.u.say = "Stopped."
			r.ask()
			kinds := r.until(over(r))
			if r.u.tones != 1 || kinds[evStreamAudio] != 0 || len(r.u.acted) != 1 {
				t.Errorf("tones %d, events %v, acted %q", r.u.tones, kinds, r.u.acted)
			}
		})
	}
	t.Run("cut", func(t *testing.T) {
		r := newOfflineRig(t, newRecognizer(t, "stop", false, false, speaking{voice: "en_US-x", how: "cut"}).addr)
		r.u.say = "Stopped."
		r.ask()
		if kinds := r.until(over(r)); kinds[evPlayed] != 1 || r.u.tones != 0 {
			t.Errorf("tones %d, events %v", r.u.tones, kinds)
		}
	})
}

func TestHomeAssistantBackDuringTheAnswerChangesNothing(t *testing.T) {
	hold, said := make(chan struct{}), make(chan string, 1)
	r := newOfflineRig(t, newRecognizer(t, "stop", false, false, speaking{voice: "en_US-x", hold: hold, said: said}).addr)
	r.u.say = "Stopped."
	haStarts := 0
	r.ha.start = func(string) error { haStarts++; return nil }
	r.ask()
	<-said
	r.ready = true
	r.homeListens(true)
	r.handle(event{kind: evStreamAudio, audio: make([]byte, 320)})
	r.handle(event{kind: evStreamEnd})
	r.handle(event{kind: evRunEnd})
	r.handle(event{kind: evError, code: "tts-failed"})
	if r.phase != phaseThinking {
		t.Fatalf("phase %s after home assistant's events", r.phase)
	}
	close(hold)
	kinds := r.until(over(r))
	if kinds[evPlayed] != 1 || r.u.tones != 0 || len(r.u.acted) != 1 || haStarts != 0 {
		t.Errorf("events %v, tones %d, acted %q, home assistant %d", kinds, r.u.tones, r.u.acted, haStarts)
	}
}

// A turn given up on while the answer is on its way says nothing.
func TestCancelingTheAnswerSaysNothing(t *testing.T) {
	hold, said := make(chan struct{}), make(chan string, 1)
	r := newOfflineRig(t, newRecognizer(t, "stop", false, false, speaking{voice: "en_US-x", hold: hold, said: said}).addr)
	r.u.say = "Stopped."
	r.ask()
	<-said
	r.handle(event{kind: evCancel})
	r.flush()
	close(hold)
	select {
	case e := <-r.events:
		if e.offline != nil {
			t.Errorf("event %v after the cancel", e.kind)
		}
	case <-time.After(300 * time.Millisecond):
	}
	if r.phase != phaseIdle || r.u.tones != 0 {
		t.Errorf("phase %s, tones %d", r.phase, r.u.tones)
	}
}

// The server is asked what it offers once Home Assistant has been gone a moment, then no more often than
// warmEvery, and not once it is back.
func TestTheServiceIsWarmedWhileHomeAssistantIsAway(t *testing.T) {
	stt := newRecognizer(t, "", false, false, speaking{voice: "en_US-x"})
	r := newOfflineRig(t, stt.addr)
	asked := func(want int32) {
		t.Helper()
		r.service.mu.Lock()
		asking := r.service.asking
		r.service.mu.Unlock()
		if asking != nil {
			<-asking
		}
		if n := stt.described.Load(); n != want {
			t.Fatalf("asked %d times, want %d", n, want)
		}
	}
	r.later(warmAfter - time.Second)
	asked(0)
	r.later(time.Second)
	asked(1)
	r.later(warmEvery - time.Second)
	asked(1)
	r.wake()
	r.handle(event{kind: evCancel})
	r.flush()
	streams.Wait() // its audio reads the clock that is moved next
	asked(1)
	r.later(time.Second)
	asked(2)
	r.ready = true
	r.homeListens(true)
	r.later(time.Hour)
	asked(2)
}

func TestAWakeWordWakesTheServiceAtOnce(t *testing.T) {
	stt := newRecognizer(t, "", false, false)
	r := newOfflineRig(t, stt.addr)
	r.wake()
	if _, speaks := r.service.voiceFor(t.Context(), stt.addr, "en"); speaks || stt.described.Load() != 1 {
		t.Errorf("speaks %v, asked %d", speaks, stt.described.Load())
	}
}

func TestWithNoServiceSetThereIsNoTraffic(t *testing.T) {
	r := newOfflineRig(t, "")
	r.later(time.Hour)
	r.wake()
	r.service.mu.Lock()
	defer r.service.mu.Unlock()
	if r.service.asking != nil || !r.service.asked.IsZero() {
		t.Error("a service was asked with none set")
	}
}
