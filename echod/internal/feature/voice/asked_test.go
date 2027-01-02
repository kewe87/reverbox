package voice

import (
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// chimedAs records which sound each audible chime was: true for a follow-up's.
func chimedAs(t *testing.T) *[]bool {
	t.Helper()
	var got []bool
	was := wakeChime
	wakeChime = func(slot int, followUp bool) {
		if toneOf := config.Get().Wake.Words[slot]; followUp && toneOf.FollowUpTone == config.ToneNone {
			return
		}
		got = append(got, followUp)
	}
	t.Cleanup(func() { wakeChime = was })
	return &got
}

// A question Home Assistant asks (start_conversation) sounds like a follow-up: a wake sound straight
// after the question passes for an answer to it. Every other turn keeps its own sound.
func TestWhichSoundATurnMakes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		followUp config.Tone
		turn     nextTurn
		want     []bool
	}{
		{"asked, follow-up tone none", config.ToneNone, nextTurn{asked: true}, nil},
		{"asked, follow-up tone of its own", config.ToneChirp, nextTurn{asked: true}, []bool{true}},
		{"wake word", config.ToneNone, nextTurn{woke: true}, []bool{false}},
		{"button", config.ToneNone, nextTurn{}, []bool{false}},
		{"follow-up", config.ToneChirp, nextTurn{followUp: true}, []bool{true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _ := followUpRig(t, config.DeliveryWhole, tc.followUp, true, false)
			got := chimedAs(t)
			c.handle(event{kind: evCancel})
			streams.Wait()
			tc.turn.at = time.Now()
			if !c.start(tc.turn) {
				t.Fatal("the turn did not start")
			}
			if !slices.Equal(*got, tc.want) {
				t.Errorf("chimes (follow-up's sound?) = %v, want %v", *got, tc.want)
			}
			if c.followUp != tc.turn.followUp || !c.followUp && c.followUps != 0 {
				t.Errorf("followUp=%v followUps=%d: only a follow-up counts as one", c.followUp, c.followUps)
			}
		})
	}
}

// The turn for a question hears from where the question ended: none of the question, and all of an
// answer given before the turn opened.
func TestAnAskedTurnHearsFromTheEndOfTheQuestion(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		t.Run(fmt.Sprintf("echo cancellation %v", cancel), func(t *testing.T) {
			c, gotHistory, _ := followUpRig(t, config.DeliveryWhole, config.ToneNone, cancel, false)
			c.handle(event{kind: evCancel})
			streams.Wait()

			url, release := shortSpeechAt(t, speaker.Rate, 250*time.Millisecond)
			close(release)
			c.announce(esphome.Announce{MediaID: url, Text: "Still there?", StartConversation: true})
			ev := next(t, c, evStart)
			if ev.replyEnd.IsZero() {
				t.Fatal("played announcement left replyEnd zero")
			}
			time.Sleep(200 * time.Millisecond) // the turn opens a little late; the answer does not wait
			c.handle(ev)
			hist, openedAt := gotHistory()

			clear := followUpClearLag(c.speakerLatency(), false)
			most := openedAt.Sub(ev.replyEnd) - clear - captureLag
			if hist > most {
				t.Errorf("history = %v reaches into the question (at most %v)", hist, most)
			}
			if hist < most-50*time.Millisecond {
				t.Errorf("history = %v, want about %v: an immediate answer is cut off", hist, most)
			}
		})
	}
}

// A question that could not be played to its end may still have been heard in part.
func TestAnAskedTurnStaysOutOfAFailedQuestion(t *testing.T) {
	c, _, _ := followUpRig(t, config.DeliveryWhole, config.ToneNone, true, false)
	c.handle(event{kind: evCancel})
	streams.Wait()

	c.announce(esphome.Announce{MediaID: "http://127.0.0.1:1/gone.wav", Text: "Still there?", StartConversation: true})
	if ev := next(t, c, evStart); ev.replyEnd.IsZero() {
		t.Fatal("a failed question left replyEnd zero: the turn would reach back into it")
	}
}

// A recording as the follow-up tone is kept out of an asked turn as a recorded wake sound is.
func TestARecordedFollowUpToneIsNotSentForAQuestion(t *testing.T) {
	ownWakeSound(t)
	c, _, _ := followUpRig(t, config.DeliveryWhole, config.ToneHA, true, false)
	if err := config.Set().Wake(0).Tone(config.ToneNone); err != nil {
		t.Fatal(err)
	}
	c.handle(event{kind: evCancel})
	streams.Wait()

	request := constantFor(time.Second, saidRequest)
	c.listen = func(string, time.Duration) (<-chan []int16, []int16, func()) {
		ch := make(chan []int16, 1024)
		for f := range slices.Chunk(soundIn(request), mic.FrameSamples) {
			ch <- f
		}
		close(ch)
		return ch, nil, func() {}
	}
	var sent []int16
	c.ha.send = func(d, _ []byte) error {
		for i := 0; i+1 < len(d); i += 2 {
			sent = append(sent, int16(binary.LittleEndian.Uint16(d[i:])))
		}
		return nil
	}
	c.out = make(chan func() error, 8192)
	if !c.start(nextTurn{asked: true, at: time.Now()}) {
		t.Fatal("the turn did not start")
	}
	streams.Wait()
	for len(c.out) > 0 {
		_ = (<-c.out)()
	}
	checkKeptOut(t, sent, request)
}
