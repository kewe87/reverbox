package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// The levels of the made-up audio, each a steady value of its own so what was sent can be told apart.
const (
	saidWord    = 3000
	saidRequest = 2000
	saidOn      = 1800
	heardTone   = 12345 // what the canceller leaves of the recording
	roomQuiet   = 10
)

const ownLength = 600 * time.Millisecond

// ownWakeSound gives the device a wake sound of the owner's own, ownLength long, for one test.
func ownWakeSound(t *testing.T) {
	t.Helper()
	was := speaker.SoundsDir
	speaker.SoundsDir = t.TempDir()
	t.Cleanup(func() { speaker.SoundsDir = was })

	frames := int(ownLength * speaker.Rate / time.Second)
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+frames*2))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(speaker.Rate), uint32(speaker.Rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(frames*2))
	for range frames {
		_ = binary.Write(&b, binary.LittleEndian, int16(8000))
	}
	if err := os.WriteFile(filepath.Join(speaker.SoundsDir, "wake_word_triggered.wav"), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func constantFor(d time.Duration, v int16) []int16 { return slices.Repeat([]int16{v}, samplesIn(d)) }

// kept is a backend that keeps the samples it is sent.
type kept struct {
	sink
	all []int16
}

func (k *kept) Audio(f []byte) error {
	for i := 0; i+1 < len(f); i += 2 {
		k.all = append(k.all, int16(binary.LittleEndian.Uint16(f[i:])))
	}
	return nil
}

type ownRun struct {
	tone     config.Tone
	noCancel bool
	followUp bool
	chimed   time.Duration            // before the end of the history; negative for a sound not yet played
	late     time.Duration            // how long after the history a sound already played begins to be heard
	heard    time.Duration            // likewise for the wake word
	wake     int                      // the history's samples of wake word audio
	held     bool                     // the sound waits for Home Assistant's check, and plays after before
	wait     *firstListen             // the sound waits for the talker to stop
	accepted func(feed func([]int16)) // run once a held sound is due, before live is fed
	pre      []int16
	before   []int16 // live audio ahead of a held sound's playing
	live     []int16
}

// send pumps r through a turn and returns what was sent and whether the device heard the end of speech.
func (r ownRun) send(t *testing.T) ([]int16, bool) {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if r.tone == "" {
		r.tone = config.ToneHA
	}
	if err := config.Set().Wake(0).Tone(r.tone); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Microphone().Cancel(!r.noCancel); err != nil {
		t.Fatal(err)
	}
	c := &conversation{source: mic.New(), out: make(chan func() error, 8192), events: make(chan event, 64)}
	be := &kept{}
	in := make(chan []int16)
	var chimePlayed chan struct{}
	var played <-chan struct{}
	if r.held {
		chimePlayed = make(chan struct{})
		played = chimePlayed
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.pumpHeard(context.Background(), be, 0, r.followUp, r.followUp, false, holdsForTone(0, r.followUp), "turn", r.chimed, r.late, r.heard,
			0, 0, r.pre, r.wake, nil, false, played, r.wait, in)
	}()
	feed := func(s []int16) {
		for f := range slices.Chunk(s, mic.FrameSamples) {
			in <- f
		}
	}
	feed(r.before)
	if r.held {
		in <- nil // the frame before it is done with once this one is taken
		close(chimePlayed)
		if r.accepted != nil {
			r.accepted(feed)
		}
	}
	feed(r.live)
	close(in)
	<-done
	for len(c.out) > 0 {
		_ = (<-c.out)()
	}
	ended := false
	for len(c.events) > 0 {
		if (<-c.events).kind == evSpokeEnd {
			ended = true
		}
	}
	return be.all, ended
}

// soundIn is live audio from the moment a sound is queued: the speaker's latency, what the canceller
// leaves of the sound, its tail, and then what follows.
func soundIn(after ...[]int16) []int16 {
	lead := speaker.Get().Latency() + captureLag
	s := slices.Concat(constantFor(lead, roomQuiet), constantFor(ownLength, heardTone), constantFor(speaker.HardwareTail+100*time.Millisecond, roomQuiet))
	return slices.Concat(append([][]int16{s}, after...)...)
}

func count(s []int16, v int16) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

// checkKeptOut is that none of the recording was sent, and all of the request was, after the quiet.
func checkKeptOut(t *testing.T, sent []int16, request []int16) {
	t.Helper()
	if n := count(sent, heardTone); n != 0 {
		t.Errorf("%d ms of the recording was sent", n*1000/mic.Rate)
	}
	if n := count(sent, request[0]); n != len(request) {
		t.Errorf("sent %d samples of the request, want %d", n, len(request))
	}
}

func TestARecordedWakeSoundIsNotSent(t *testing.T) {
	ownWakeSound(t)
	word := constantFor(time.Second, saidWord)
	request := constantFor(time.Second, saidRequest)

	t.Run("held until Home Assistant accepts", func(t *testing.T) {
		pre := slices.Concat(word, constantFor(300*time.Millisecond, roomQuiet))
		before := constantFor(200*time.Millisecond, roomQuiet)
		sent, _ := ownRun{chimed: -1, heard: 300 * time.Millisecond, wake: len(pre), held: true,
			pre: pre, before: before, live: soundIn(request)}.send(t)
		checkKeptOut(t, sent, request)
		if ahead := slices.Concat(pre, before); len(sent) < len(ahead) || !slices.Equal(sent[:len(ahead)], ahead) {
			t.Error("what was heard ahead of the sound was not sent as it was")
		}
	})
	t.Run("played as the turn opens", func(t *testing.T) {
		pre := slices.Concat(word, constantFor(50*time.Millisecond, saidOn))
		sent, _ := ownRun{chimed: -1, heard: 50 * time.Millisecond, pre: pre, live: soundIn(request)}.send(t)
		checkKeptOut(t, sent, request)
		if len(sent) < len(pre) || !slices.Equal(sent[:len(pre)], pre) {
			t.Error("the history was not sent as it was")
		}
	})
	t.Run("played at the word", func(t *testing.T) {
		ahead := slices.Concat(word, constantFor(100*time.Millisecond, roomQuiet))
		after := slices.Concat(constantFor(250*time.Millisecond, roomQuiet), request)
		pre := slices.Concat(ahead, constantFor(ownLength, heardTone), after)
		ago := durationOf(len(pre) - len(ahead))
		sent, _ := ownRun{chimed: ago, heard: ago, pre: pre, live: constantFor(200*time.Millisecond, roomQuiet)}.send(t)
		checkKeptOut(t, sent, request)
		early := len(ahead) - samplesIn(ownMargin)
		if len(sent) < early || !slices.Equal(sent[:early], pre[:early]) {
			t.Error("the history ahead of the sound was not sent as it was")
		}
	})
	t.Run("a follow-up's", func(t *testing.T) {
		pre := constantFor(200*time.Millisecond, roomQuiet)
		sent, _ := ownRun{followUp: true, chimed: -1, heard: -1, pre: pre, live: soundIn(request)}.send(t)
		checkKeptOut(t, sent, request)
	})
}

// Someone running straight on from the wake word into the request is still talking as the sound begins:
// nothing is left out, or the request would be cut in two.
func TestTalkingThroughARecordedWakeSoundSendsItAll(t *testing.T) {
	ownWakeSound(t)
	pre := slices.Concat(constantFor(time.Second, saidWord), constantFor(300*time.Millisecond, saidOn))
	before := constantFor(200*time.Millisecond, saidOn)
	live := constantFor(1500*time.Millisecond, saidOn)
	sent, _ := ownRun{chimed: -1, heard: 300 * time.Millisecond, wake: len(pre), held: true,
		pre: pre, before: before, live: live}.send(t)
	if want := slices.Concat(pre, before, live); !slices.Equal(sent, want) {
		t.Fatalf("sent %d samples, want all %d as heard", len(sent), len(want))
	}
}

// The device's own sounds, and a turn with the canceller off, are as they were.
func TestOtherWakeSoundsAreSentAsBefore(t *testing.T) {
	word := constantFor(time.Second, saidWord)
	request := constantFor(time.Second, saidRequest)
	run := func(tone config.Tone, noCancel bool) []int16 {
		pre := slices.Concat(word, constantFor(300*time.Millisecond, roomQuiet))
		sent, _ := ownRun{tone: tone, noCancel: noCancel, chimed: -1, heard: 300 * time.Millisecond,
			wake: len(pre), held: true, pre: pre, live: soundIn(request)}.send(t)
		return sent
	}
	all := slices.Concat(word, constantFor(300*time.Millisecond, roomQuiet), soundIn(request))

	t.Run("the stock sound", func(t *testing.T) {
		if sent := run(config.ToneHA, false); !slices.Equal(sent, all) {
			t.Errorf("sent %d samples, want all %d", len(sent), len(all))
		}
	})
	ownWakeSound(t)
	t.Run("a tone, with a recording on the device", func(t *testing.T) {
		if sent := run(config.ToneDing, false); !slices.Equal(sent, all) {
			t.Errorf("sent %d samples, want all %d", len(sent), len(all))
		}
	})
	t.Run("the canceller off", func(t *testing.T) {
		// Held back by the clock, so none of these frames, which arrive at once, gets through.
		sent := run(config.ToneHA, true)
		if want := all[:samplesIn(1300*time.Millisecond)]; !slices.Equal(sent, want) {
			t.Errorf("sent %d samples, want the history's %d", len(sent), len(want))
		}
	})
}

// The end of speech is heard over what is sent: not in the gap the recording leaves, and after the
// request that follows it.
func TestEndOfSpeechAroundARecordedWakeSound(t *testing.T) {
	ownWakeSound(t)
	pre := slices.Concat(constantFor(time.Second, saidWord), constantFor(300*time.Millisecond, roomQuiet))
	run := func(live []int16) bool {
		_, ended := ownRun{chimed: -1, heard: 300 * time.Millisecond, wake: len(pre), held: true,
			pre: pre, before: constantFor(200*time.Millisecond, roomQuiet), live: live}.send(t)
		return ended
	}
	if run(soundIn(constantFor(2*time.Second, roomQuiet))) {
		t.Error("the quiet around the sound ended the turn before the request")
	}
	if run(soundIn(constantFor(time.Second, saidRequest))) {
		t.Error("the turn ended while the request was being said")
	}
	if !run(soundIn(constantFor(time.Second, saidRequest), constantFor(2*time.Second, roomQuiet))) {
		t.Error("the quiet after the request did not end the turn")
	}
}

// A tablet that hears its own recording late keeps it out where it is heard, not where the speaker's
// latency would put it, whether the sound plays as the turn opens or was played at the word. What is
// said at once, ahead of the late sound, or after a pause behind it, is sent, and ends the turn.
func TestARecordedWakeSoundHeardLate(t *testing.T) {
	ownWakeSound(t)
	word := slices.Concat(constantFor(time.Second, saidWord), constantFor(50*time.Millisecond, roomQuiet))
	quiet := func(d time.Duration) []int16 { return constantFor(d, roomQuiet) }
	request := constantFor(600*time.Millisecond, saidRequest)

	// heard is what the microphones have from the moment the sound is queued: the request, if it was
	// said at once, the sound where it arrives, and what follows.
	heard := func(delay, at time.Duration, atOnce bool) []int16 {
		start := max(delay, speaker.Get().Latency()) + captureLag
		ahead := quiet(start)
		if atOnce {
			copy(ahead[samplesIn(50*time.Millisecond):], request)
		}
		after := slices.Concat(quiet(speaker.HardwareTail+100*time.Millisecond), quiet(at))
		if !atOnce {
			after = append(after, request...)
		}
		return slices.Concat(ahead, constantFor(ownLength, heardTone), after, quiet(3*time.Second))
	}

	for _, delay := range tabletDelays {
		for _, c := range []struct {
			name   string
			pause  time.Duration
			atOnce bool
		}{
			{"at once", 0, true},
			{"after the sound", 0, false},
			{"after a pause", 1200 * time.Millisecond, false},
		} {
			// Said ahead of the sound, there has to be room for it.
			if c.atOnce && delay < 700*time.Millisecond {
				continue
			}
			for _, queued := range []time.Duration{-1, 40 * time.Millisecond, 500 * time.Millisecond} {
				name := fmt.Sprintf("%v %s, queued %v", delay, c.name, queued)
				t.Run(name, func(t *testing.T) {
					echoIs(t, delay, true)
					all := heard(delay, c.pause, c.atOnce)
					r := ownRun{chimed: -1, heard: 50 * time.Millisecond, pre: word, live: all}
					if queued >= 0 {
						// Played at the word: the history runs on to queued after it.
						n := samplesIn(queued)
						r.chimed, r.late = chimedPlace(queued, speaker.Get().Latency())
						r.heard = queued
						r.pre, r.live = slices.Concat(word, all[:n]), all[n:]
					}
					sent, ended := r.send(t)
					if n := count(sent, heardTone); n != 0 {
						t.Errorf("%d ms of the recording was sent", n*1000/mic.Rate)
					}
					// In hold-free turns everything said is sent, wherever the sound falls.
					if n := count(sent, saidRequest); n != len(request) {
						t.Errorf("sent %d samples of the request, want %d", n, len(request))
					}
					if !ended {
						t.Error("the quiet after the request did not end the turn")
					}
				})
			}
		}
	}
}

// The first sample after the recording's tail is sent.
func TestTheFirstAudioAfterARecordedSoundArrives(t *testing.T) {
	o := &ownTone{length: 500 * time.Millisecond, word: -1}
	o.place(samplesIn(time.Second))
	from, to := samplesIn(time.Second-ownMargin), samplesIn(1500*time.Millisecond)
	audio := make([]int16, samplesIn(2*time.Second))
	for i := range audio {
		audio[i] = int16(i % 30000)
	}
	var sent []int16
	for f := range slices.Chunk(audio, 333) {
		ahead, after := o.split(f)
		sent = append(append(sent, ahead...), after...)
	}
	if want := slices.Concat(audio[:from], audio[to:]); !slices.Equal(sent, want) {
		t.Fatalf("sent %d samples, want %d", len(sent), len(want))
	}
}

func TestStillTalking(t *testing.T) {
	const ms = time.Millisecond
	word := constantFor(time.Second, saidWord)
	at := len(word)
	for _, l := range []struct {
		name  string
		after []int16
		word  int
		want  bool
	}{
		{"carrying on", constantFor(400*ms, saidOn), at, true},
		{"quiet after the word", constantFor(400*ms, roomQuiet), at, false},
		{"the word's own end", slices.Concat(constantFor(120*ms, saidWord), constantFor(280*ms, roomQuiet)), at, false},
		{"only half the window loud", slices.Concat(constantFor(320*ms, roomQuiet), constantFor(80*ms, saidOn)), at, false},
		{"too little after the word to tell", constantFor(250*ms, saidOn), at, false},
		{"the word not in the audio", constantFor(400*ms, saidOn), samplesIn(100 * ms), false},
		{"no word", constantFor(400*ms, saidOn), -1, false},
	} {
		if got := stillTalking(slices.Concat(word, l.after), l.word); got != l.want {
			t.Errorf("%s: %v, want %v", l.name, got, l.want)
		}
	}
}

// Through a turn of its own, from the wake to what goes to Home Assistant: the recording is left out
// for someone waiting for it, and nothing is for someone talking through it.
func TestARecordedWakeSoundHeldForHomeAssistant(t *testing.T) {
	for _, talking := range []bool{false, true} {
		t.Run(map[bool]string{true: "talking through", false: "waiting"}[talking], func(t *testing.T) {
			ownWakeSound(t)
			r := newWakeRig(t, "Home Assistant 2026.5.3")
			_ = config.Set().Wake(0).Tone(config.ToneHA)
			_ = config.Set().Microphone().Cancel(true)
			r.wakeWordAudio.Store(true)
			rec := recordChimes(t)

			const delay = 350 * time.Millisecond
			on := int16(roomQuiet)
			if talking {
				on = saidOn
			}
			r.ring = slices.Concat(constantFor(2*time.Second, saidWord), constantFor(delay, on))
			live := make(chan []int16)
			r.listen = func(_ string, d time.Duration) (<-chan []int16, []int16, func()) {
				r.mu.Lock()
				defer r.mu.Unlock()
				take := min(samplesIn(d), len(r.ring))
				return live, slices.Clone(r.ring[len(r.ring)-take:]), func() {}
			}
			r.handle(event{kind: evStart, slot: 0, woke: true, at: r.at.Add(-delay), waited: delay})

			send := func(s []int16) {
				for f := range slices.Chunk(s, mic.FrameSamples) {
					select {
					case live <- f:
					case <-time.After(2 * time.Second):
						t.Fatal("the turn stopped taking audio")
					}
					for len(r.out) > 0 {
						_ = (<-r.out)()
					}
				}
			}
			send(constantFor(200*time.Millisecond, on))
			live <- nil
			r.handle(event{kind: evSTTStart})
			tone := int16(heardTone)
			if talking {
				tone = saidOn
			}
			lead := speaker.Get().Latency() + captureLag
			send(slices.Concat(constantFor(lead, on), constantFor(ownLength, tone),
				constantFor(speaker.HardwareTail+100*time.Millisecond, roomQuiet), constantFor(500*time.Millisecond, saidRequest)))
			close(live)
			r.drain()

			if n, want := rec.count.Load(), map[bool]int32{false: 1, true: 0}[talking]; n != want {
				t.Errorf("the sound played %d times, want %d", n, want)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			sent := make([]int16, len(r.data)/2)
			for i := range sent {
				sent[i] = int16(binary.LittleEndian.Uint16(r.data[2*i:]))
			}
			if n, want := count(sent, saidRequest), samplesIn(500*time.Millisecond); n != want {
				t.Errorf("sent %d samples of the request, want %d", n, want)
			}
			if talking {
				if n, want := count(sent, saidOn), samplesIn(delay+200*time.Millisecond+lead+ownLength); n != want {
					t.Errorf("sent %d samples of what was said through the sound, want all %d", n, want)
				}
			} else if n := count(sent, heardTone); n != 0 {
				t.Errorf("%d ms of the recording was sent", n*1000/mic.Rate)
			}
		})
	}
}
