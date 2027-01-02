package voice

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// The delays a tablet's own output and a Bluetooth speaker put between a sound and the microphones.
var firstListenDelays = []time.Duration{0, 190 * time.Millisecond}

// waiting is a sound left to the pump for a word heard at saidWord, counting how often it played.
func waiting(plays *int) *firstListen {
	return &firstListen{peak: loudest(constantFor(time.Second, saidWord)), play: func() { *plays++ }}
}

// The turn's history starts where the word was heard, and the first of the live audio runs up to
// listenFirstFor after that, where the sound is decided on.
const (
	historyAfterWord = 100 * time.Millisecond
	upToTheDecision  = listenFirstFor - historyAfterWord
)

// Said in one breath with the word, a request is sent whole and no sound is played over it.
func TestNoRecordedSoundForSomeoneCarryingOn(t *testing.T) {
	ownWakeSound(t)
	for _, delay := range firstListenDelays {
		for name, before := range map[string][]int16{
			"straight on":         constantFor(upToTheDecision, saidOn),
			"after a short pause": slices.Concat(constantFor(150*time.Millisecond, roomQuiet), constantFor(100*time.Millisecond, saidOn)),
		} {
			t.Run(delay.String()+" "+name, func(t *testing.T) {
				echoIs(t, delay, true)
				var plays int
				pre, live := constantFor(historyAfterWord, before[len(before)-1]), constantFor(1500*time.Millisecond, saidRequest)
				if name != "straight on" {
					pre = constantFor(historyAfterWord, roomQuiet)
				}
				sent, _ := ownRun{chimed: -1, heard: historyAfterWord, pre: pre, before: before, live: live,
					wait: waiting(&plays)}.send(t)
				if plays != 0 {
					t.Errorf("the sound played %d times over the request", plays)
				}
				if want := slices.Concat(pre, before, live); !slices.Equal(sent, want) {
					t.Errorf("sent %d samples, want all %d as heard", len(sent), len(want))
				}
			})
		}
	}
}

// Someone stopping at the word gets the sound, which is kept out; the request said after it is sent, as
// is everything heard before it, and the quiet after the request ends the turn.
func TestARecordedSoundForSomeoneWhoStopped(t *testing.T) {
	ownWakeSound(t)
	request := constantFor(600*time.Millisecond, saidRequest)
	for _, delay := range firstListenDelays {
		t.Run(delay.String(), func(t *testing.T) {
			echoIs(t, delay, true)
			var plays int
			pre, before := constantFor(historyAfterWord, roomQuiet), constantFor(upToTheDecision, roomQuiet)
			lead := max(delay, speaker.Get().Latency()) + captureLag
			live := slices.Concat(constantFor(lead, roomQuiet), constantFor(ownLength, heardTone),
				constantFor(speaker.HardwareTail+100*time.Millisecond, roomQuiet), request, constantFor(3*time.Second, roomQuiet))
			sent, ended := ownRun{chimed: -1, heard: historyAfterWord, pre: pre, before: before, live: live,
				wait: waiting(&plays)}.send(t)
			if plays != 1 {
				t.Errorf("the sound played %d times, want once", plays)
			}
			checkKeptOut(t, sent, request)
			if ahead := slices.Concat(pre, before); len(sent) < len(ahead) || !slices.Equal(sent[:len(ahead)], ahead) {
				t.Error("what was heard ahead of the sound was not sent as it was")
			}
			if !ended {
				t.Error("the quiet after the request did not end the turn")
			}
		})
	}
}

// Held for Home Assistant's check, the sound is decided on when it is due.
func TestAHeldRecordedSoundIsNotPlayedOverTheRequest(t *testing.T) {
	ownWakeSound(t)
	var plays int
	pre, before, live := constantFor(historyAfterWord, saidOn), constantFor(600*time.Millisecond, saidOn), constantFor(time.Second, saidOn)
	sent, _ := ownRun{chimed: -1, heard: historyAfterWord, held: true, pre: pre, before: before, live: live,
		wait: waiting(&plays)}.send(t)
	if want := slices.Concat(pre, before, live); plays != 0 || !slices.Equal(sent, want) {
		t.Errorf("played %d times, sent %d samples, want none and all %d", plays, len(sent), len(want))
	}
}

// Home Assistant's verdict on a wake word comes some way into the turn, or its fallback a second in, and
// a held sound is due then.
var verdicts = []time.Duration{370 * time.Millisecond, time.Second}

// Played on the verdict for someone who had stopped, the sound is not sent, and a request begun the
// moment its tail is over is sent whole, its first word with it.
func TestASoundPlayedOnTheVerdictIsNotSent(t *testing.T) {
	ownWakeSound(t)
	request := constantFor(600*time.Millisecond, saidRequest)
	for _, delay := range firstListenDelays {
		for _, verdict := range verdicts {
			t.Run(delay.String()+" after "+verdict.String(), func(t *testing.T) {
				echoIs(t, delay, true)
				var plays int
				pre, before := constantFor(historyAfterWord, roomQuiet), constantFor(verdict, roomQuiet)
				lead := max(delay, speaker.Get().Latency()) + captureLag
				live := slices.Concat(constantFor(lead, roomQuiet), constantFor(ownLength, heardTone),
					constantFor(speaker.HardwareTail+speaker.Get().WakeDelay(), roomQuiet), request)
				sent, _ := ownRun{chimed: -1, heard: historyAfterWord, held: true, pre: pre, before: before, live: live,
					wait: waiting(&plays)}.send(t)
				if plays != 1 {
					t.Errorf("the sound played %d times, want once", plays)
				}
				checkKeptOut(t, sent, request)
				if ahead := slices.Concat(pre, before); len(sent) < len(ahead) || !slices.Equal(sent[:len(ahead)], ahead) {
					t.Error("what was heard ahead of the sound was not sent as it was")
				}
			})
		}
	}
}

// Someone still talking when the verdict comes gets no sound, and everything is sent.
func TestNoSoundOnTheVerdictForSomeoneStillTalking(t *testing.T) {
	ownWakeSound(t)
	for _, verdict := range verdicts {
		t.Run(verdict.String(), func(t *testing.T) {
			var plays int
			pre, before := constantFor(historyAfterWord, saidOn), constantFor(verdict, saidOn)
			live := constantFor(time.Second, saidRequest)
			sent, _ := ownRun{chimed: -1, heard: historyAfterWord, held: true, pre: pre, before: before, live: live,
				wait: waiting(&plays)}.send(t)
			if want := slices.Concat(pre, before, live); plays != 0 || !slices.Equal(sent, want) {
				t.Errorf("played %d times, sent %d samples, want none and all %d", plays, len(sent), len(want))
			}
		})
	}
}

// Words begun after the decision, while the sound plays, are lost up to the end of its tail. What is said
// after that is sent.
func TestWordsSaidOverTheSoundAreLostUpToItsEnd(t *testing.T) {
	ownWakeSound(t)
	var plays int
	pre, before := constantFor(historyAfterWord, roomQuiet), constantFor(verdicts[0], roomQuiet)
	lead := speaker.Get().Latency() + captureLag
	const quiet = 200 * time.Millisecond // of the sound, before someone talks over the rest of it
	over := ownLength - quiet + speaker.HardwareTail + speaker.Get().WakeDelay()
	after := constantFor(500*time.Millisecond, saidOn)
	live := slices.Concat(constantFor(lead, roomQuiet), constantFor(quiet, heardTone), constantFor(over, saidRequest), after)
	sent, _ := ownRun{chimed: -1, heard: historyAfterWord, held: true, pre: pre, before: before, live: live,
		wait: waiting(&plays)}.send(t)
	if n := count(sent, saidRequest); n != 0 {
		t.Errorf("%d ms of what was said over the sound was sent", n*1000/mic.Rate)
	}
	if n := count(sent, saidOn); n != len(after) {
		t.Errorf("sent %d samples of what was said after it, want %d", n, len(after))
	}
}

// The sound waits for the later of the verdict and the listening past the word, not for one after the
// other.
func TestTheSoundWaitsForTheLaterOfTheTwo(t *testing.T) {
	ownWakeSound(t)
	for _, verdict := range []time.Duration{100 * time.Millisecond, 600 * time.Millisecond} {
		t.Run(verdict.String(), func(t *testing.T) {
			played := make(chan struct{}, 1)
			wait := &firstListen{peak: loudest(constantFor(time.Second, saidWord)), play: func() { played <- struct{}{} }}
			short := max(listenFirstFor-historyAfterWord-verdict, 0) // still to be heard past the word
			ownRun{chimed: -1, heard: historyAfterWord, held: true, pre: constantFor(historyAfterWord, roomQuiet),
				before: constantFor(verdict, roomQuiet), live: constantFor(200*time.Millisecond, roomQuiet), wait: wait,
				accepted: func(feed func([]int16)) {
					if short > 0 {
						select {
						case <-played:
							t.Error("played before enough was heard past the word")
						case <-time.After(100 * time.Millisecond):
						}
						feed(constantFor(short, roomQuiet))
					}
					select {
					case <-played:
					case <-time.After(2 * time.Second):
						t.Error("not played")
					}
				}}.send(t)
		})
	}
}

// A follow-up that makes no sound is sent as heard.
func TestAFollowUpWithoutASoundIsSentAsHeard(t *testing.T) {
	ownWakeSound(t)
	pre, live := constantFor(300*time.Millisecond, saidOn), constantFor(time.Second, saidRequest)
	sent, _ := ownRun{tone: config.ToneNone, followUp: true, chimed: -1, heard: -1, pre: pre, live: live}.send(t)
	if want := slices.Concat(pre, live); !slices.Equal(sent, want) {
		t.Errorf("sent %d samples, want all %d as heard", len(sent), len(want))
	}
}

// A recorded sound is not played at the word but left to the turn, save for a slot an add-on answers
// live, whose audio the turn's pump does not see.
func TestChimeNowLeavesARecordedSoundToTheTurn(t *testing.T) {
	ownWakeSound(t)
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	_ = config.Set().Wake(0).Tone(config.ToneHA)
	_ = config.Set().Microphone().Cancel(true)
	chimes := countChimes(t)
	v := wakeCallVoice()
	if at := v.ChimeNow(0); !at.IsZero() || *chimes != 0 {
		t.Errorf("played %d times at the word", *chimes)
	}
	if err := config.Set().Wake(0).Talk("chat"); err != nil {
		t.Fatal(err)
	}
	if at := v.ChimeNow(0); at.IsZero() || *chimes != 1 {
		t.Errorf("a live slot's: played %d times at the word, want once", *chimes)
	}
}

// Through a turn of its own, from the wake: the sound is not played as the turn opens, and then only for
// someone who has stopped. The history of such a turn does not hold the word, so its level is looked up.
func TestAWakeWithARecordedSoundListensFirst(t *testing.T) {
	for _, talking := range []bool{false, true} {
		t.Run(map[bool]string{true: "carrying on", false: "stopped"}[talking], func(t *testing.T) {
			ownWakeSound(t)
			r := newWakeRig(t, "Home Assistant 2026.5.3")
			_ = config.Set().Wake(0).Tone(config.ToneHA)
			_ = config.Set().Microphone().Cancel(true)
			rec := recordChimes(t)

			const delay = 100 * time.Millisecond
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
			if n := rec.count.Load(); n != 0 {
				t.Fatalf("the sound played %d times as the turn opened", n)
			}

			said := constantFor(1500*time.Millisecond, on)
			for f := range slices.Chunk(said, mic.FrameSamples) {
				select {
				case live <- f:
				case <-time.After(2 * time.Second):
					t.Fatal("the turn stopped taking audio")
				}
				for len(r.out) > 0 {
					_ = (<-r.out)()
				}
			}
			close(live)
			r.drain()

			want := int32(1)
			if talking {
				want = 0
			}
			if n := rec.count.Load(); n != want {
				t.Errorf("the sound played %d times, want %d", n, want)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			sent := make([]int16, len(r.data)/2)
			for i := range sent {
				sent[i] = int16(binary.LittleEndian.Uint16(r.data[2*i:]))
			}
			if talking {
				if n, atLeast := count(sent, saidOn), samplesIn(delay)+len(said); n < atLeast {
					t.Errorf("sent %d samples of the request, want all %d", n, atLeast)
				}
			}
		})
	}
}

// noisy is d of a room's noise at the RMS level noise, swinging by 2 dB from one 20 ms to the next, with a
// voice snr dB above it on top where snr is above zero.
func noisy(r *rand.Rand, d time.Duration, noise, snr float64) []int16 {
	s := make([]int16, samplesIn(d))
	var room, voice float64
	for i := range s {
		if i%mic.FrameSamples == 0 {
			room = noise * math.Pow(10, (r.Float64()*4-2)/20)
			voice = 0
			if snr > 0 {
				voice = noise * math.Pow(10, (snr+r.Float64()*4-2)/20)
			}
		}
		s[i] = int16(max(-32768, min(32767, math.Round(r.NormFloat64()*math.Hypot(room, voice)))))
	}
	return s
}

// Through a turn from the wake, in a quiet room and in a noisy one: the sound plays for someone who has
// stopped and not for someone carrying on. With too little heard before the word to know the room, noise
// close to the word counts as talk.
func TestTheRoomIsNotTakenForTalk(t *testing.T) {
	const quietRoom, noise = 10, 600
	type room struct {
		name     string
		noise    float64
		snr      float64       // of the voice over the noise, in dB
		ahead    time.Duration // of the room, before the word
		talking  bool
		wantPlay bool
	}
	rooms := []room{
		{"quiet stopped", quietRoom, 45, 3 * time.Second, false, true},
		{"quiet carrying on", quietRoom, 45, 3 * time.Second, true, false},
		{"noise, nothing ahead, stopped", noise, 6, 0, false, false},
	}
	for _, snr := range []float64{6, 8, 10, 15, 20} {
		db := strconv.Itoa(int(snr))
		rooms = append(rooms,
			room{"noise " + db + " dB stopped", noise, snr, 3 * time.Second, false, true},
			room{"noise " + db + " dB carrying on", noise, snr, 3 * time.Second, true, false})
	}
	for _, c := range rooms {
		t.Run(c.name, func(t *testing.T) {
			for seed := range uint64(20) {
				ownWakeSound(t)
				r := newWakeRig(t, "Home Assistant 2026.5.3")
				_ = config.Set().Wake(0).Tone(config.ToneHA)
				_ = config.Set().Microphone().Cancel(true)
				rec := recordChimes(t)
				rng := rand.New(rand.NewPCG(seed, 1))
				on := 0.0
				if c.talking {
					on = c.snr
				}

				const delay = 100 * time.Millisecond
				r.ring = slices.Concat(noisy(rng, c.ahead, c.noise, 0), noisy(rng, 700*time.Millisecond, c.noise, c.snr),
					noisy(rng, delay, c.noise, on))
				live := make(chan []int16)
				r.listen = func(_ string, d time.Duration) (<-chan []int16, []int16, func()) {
					r.mu.Lock()
					defer r.mu.Unlock()
					take := min(samplesIn(d), len(r.ring))
					return live, slices.Clone(r.ring[len(r.ring)-take:]), func() {}
				}
				r.handle(event{kind: evStart, slot: 0, woke: true, at: r.at.Add(-delay), waited: delay})
				for f := range slices.Chunk(noisy(rng, time.Second, c.noise, on), mic.FrameSamples) {
					select {
					case live <- f:
					case <-time.After(2 * time.Second):
						t.Fatal("the turn stopped taking audio")
					}
					for len(r.out) > 0 {
						_ = (<-r.out)()
					}
				}
				close(live)
				r.drain()

				if got := rec.count.Load() == 1; got != c.wantPlay {
					t.Errorf("seed %d: played %d times, want played %v", seed, rec.count.Load(), c.wantPlay)
				}
			}
		})
	}
}
