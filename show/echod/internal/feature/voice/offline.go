package voice

// A wake word's turn while Home Assistant's pipeline is not there, for a device with a speech recognizer
// of its own set (OfflineHandler): what is said goes to that Wyoming server, and the few things the
// device can do by itself are done (feature/offlinecmd). Where the server can speak the language too, the
// answer is spoken by it and played as a reply is; otherwise a tone answers. Nothing is written on the
// screen, and nothing of the turn is Home Assistant's, also when it is back before the turn ends.
//
// The server may need seconds to load its models, so it is asked what it offers, which wakes it, as soon
// as Home Assistant has been gone a moment, and at the wake word.

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/activity"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wyoming"
)

// OfflineHandler is what understands a turn without Home Assistant.
type OfflineHandler interface {
	// Recognizer is the speech-to-text server (host:port) and the language spoken; ok false where there
	// is none, or nothing understands the language, and then nothing here changes.
	Recognizer() (addr, language string, ok bool)
	// Act does what was heard; phrase is the wake word's, which the transcript may begin with. say is
	// the sentence that answers, for a server that can speak it ("" for none), and tone the sound that
	// answers where nothing is spoken. Both run on the conversation's goroutine and must not block.
	Act(heard, phrase string) (say string, tone func())
}

var offlineHandler OfflineHandler

// SetOffline installs what understands a turn without Home Assistant; only as the program starts.
func SetOffline(h OfflineHandler) { offlineHandler = h }

// offlineRecognizer is the server a turn without Home Assistant would be sent to.
func offlineRecognizer() (addr, language string, ok bool) {
	if offlineHandler == nil {
		return "", "", false
	}
	return offlineHandler.Recognizer()
}

const (
	// warmAfter is how long the pipeline has to have been gone before the server is woken ahead of a
	// wake word, and warmEvery how often it is asked at most, short of the five minutes after which a
	// server may put its models away. warmWait is how long one asking may take.
	warmAfter = 10 * time.Second
	warmEvery = 4 * time.Minute
	warmWait  = 8 * time.Second
)

// offlineService is what the server last said it offers. Asked from the conversation, answered off it.
type offlineService struct {
	mu             sync.Mutex
	addr, language string
	asked          time.Time
	failed         bool
	voice          string
	speaks         bool
	asking         chan struct{} // closed when the asking under way is done
}

// warm asks the server what it offers, unless it was asked within warmEvery. One that did not answer is
// asked again at the next wake word, when somebody is waiting for it.
func (s *offlineService) warm(addr, language string, now time.Time, woke bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	same := s.addr == addr && s.language == language
	if s.asking != nil && same || same && now.Sub(s.asked) < warmEvery && !(woke && s.failed) {
		return
	}
	if !same {
		s.voice, s.speaks = "", false
	}
	ctx, stop := context.WithTimeout(context.Background(), warmWait)
	done := make(chan struct{})
	s.addr, s.language, s.asked, s.failed, s.asking = addr, language, now, false, done
	safe.Go("offline speech server", func() {
		defer stop()
		voice, speaks, err := wyoming.Speaker(ctx, addr, language)
		s.mu.Lock()
		defer s.mu.Unlock()
		defer close(done)
		if s.asking != done {
			return // another has been asked since
		}
		s.asking = nil
		if err != nil {
			s.failed = true
			slog.Debug("the speech server did not say what it offers", "addr", addr, "err", err)
			return
		}
		s.voice, s.speaks = voice, speaks
	})
}

// voiceFor is the voice to have addr speak language with, waiting for an asking under way; speaks false
// where it cannot, or has never said that it can.
func (s *offlineService) voiceFor(ctx context.Context, addr, language string) (voice string, speaks bool) {
	s.mu.Lock()
	asking := s.asking
	s.mu.Unlock()
	if asking != nil {
		select {
		case <-asking:
		case <-ctx.Done():
			return "", false
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.addr != addr || s.language != language {
		return "", false
	}
	return s.voice, s.speaks
}

// warmCheck wakes the server once Home Assistant's pipeline has been gone a moment, and keeps it awake
// while it stays gone.
func (c *conversation) warmCheck() {
	since := c.homeLost.Load()
	if since == 0 || c.now().Sub(time.Unix(0, since)) < warmAfter || c.ha.Ready() || config.Get().Brain.Direct() {
		return
	}
	if addr, language, ok := offlineRecognizer(); ok {
		c.service.warm(addr, language, c.now(), false)
	}
}

var (
	// offlineWait is how long the recognizer has, from the end of speech, to connect, take the audio
	// and write it down. A variable so the tests need not wait for it.
	offlineWait = 8 * time.Second

	// speakWait is how long the answer has to begin to arrive. A variable so the tests need not wait.
	speakWait = 10 * time.Second

	// offlineMost bounds the audio one turn keeps.
	offlineMost = 30 * mic.Rate * 2
)

// offlineTurn is the backend of one such turn. One a turn, so that what an earlier one still sends in
// is told apart from this one's.
type offlineTurn struct {
	addr, language, phrase string

	post   func(event)
	ctx    context.Context
	cancel context.CancelFunc

	mu  sync.Mutex
	pcm []byte

	tone func() // the answer's, on the conversation's goroutine
}

func newOfflineTurn(post func(event), addr, language, phrase string) *offlineTurn {
	ctx, cancel := context.WithCancel(context.Background())
	return &offlineTurn{addr: addr, language: language, phrase: phrase, post: post, ctx: ctx, cancel: cancel}
}

func (o *offlineTurn) Name() string       { return "offline commands" }
func (o *offlineTurn) Ready() bool        { return true }
func (o *offlineTurn) Start(string) error { return nil }

func (o *offlineTurn) Audio(frame []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pcm)+len(frame) <= offlineMost {
		o.pcm = append(o.pcm, frame...)
	}
	return nil
}

// End has the utterance written down, off the send queue: Stop has to get through meanwhile.
func (o *offlineTurn) End() error {
	o.mu.Lock()
	pcm := o.pcm
	o.pcm = nil
	o.mu.Unlock()
	safe.Go("offline commands", func() {
		ctx, done := context.WithTimeout(o.ctx, offlineWait)
		defer done()
		heard, err := transcribe(ctx, config.Brain{STT: o.addr, Language: o.language}, pcm)
		if o.ctx.Err() != nil {
			return
		}
		o.post(event{kind: evOffline, offline: o, text: heard, err: err})
	})
	return nil
}

func (o *offlineTurn) Stop() error {
	o.cancel()
	return nil
}

// speak has the server say text and posts the speech as a streamed reply's, as the direct pipeline
// does. Where nothing of it arrives, the conversation is told to sound the tone instead.
func (o *offlineTurn) speak(service *offlineService, text string) {
	ctx, cancel := context.WithCancel(o.ctx)
	defer cancel()
	late := time.AfterFunc(speakWait, cancel)
	defer late.Stop()

	spoken := false
	if voice, speaks := service.voiceFor(ctx, o.addr, o.language); speaks {
		out := newDirect(func(e event) {
			if e.kind == evStreamAudio && len(e.audio) == 0 {
				return
			}
			late.Stop()
			spoken = true
			e.offline = o
			o.post(e)
		})
		if _, err := out.say(ctx, config.Brain{TTS: o.addr, Voice: voice}, text); err != nil && o.ctx.Err() == nil {
			slog.Warn("the speech server did not speak the answer", "addr", o.addr, "err", err)
		}
	}
	switch {
	case o.ctx.Err() != nil:
	case spoken:
		o.post(event{kind: evStreamEnd, offline: o})
	default:
		o.post(event{kind: evOfflineMute, offline: o})
	}
}

// offlineMute ends a turn whose answer is not spoken.
func (c *conversation) offlineMute() {
	o, ok := c.be.(*offlineTurn)
	if !ok || c.phase != phaseThinking {
		return
	}
	c.idle("offline command", activity.Answered)
	c.quietAt = c.now()
	o.tone()
}

// offlineDone ends the turn the recognizer has answered, or failed to, and does what was said.
func (c *conversation) offlineDone(e event) {
	if c.phase != phaseThinking {
		return
	}
	if e.err != nil {
		slog.Warn("the speech recognizer did not answer", "addr", e.offline.addr, "err", e.err)
		c.fails(FailedError)
		c.turn.Fails("offline-stt")
		c.idle("failed", activity.Failed)
		c.trouble()
		return
	}
	slog.Info("heard without home assistant", "slot", c.slot+1, "text", activity.Said(e.text))
	// Nothing at all is a wake word nobody followed, which ends quietly as it does with Home Assistant.
	if e.text == "" {
		c.idle("nothing said", activity.NoSpeech)
		return
	}
	o := e.offline
	say, tone := offlineHandler.Act(e.text, o.phrase)
	o.tone = tone
	if say == "" {
		c.offlineMute()
		return
	}
	// The turn stays at thinking until the speech begins, which plays as a reply does.
	c.arm(speakWait + warmWait)
	safe.Go("offline answer", func() { o.speak(&c.service, say) })
}

// hasOffline is whether the turn is one without Home Assistant.
func (c *conversation) hasOffline() bool {
	_, ok := c.be.(*offlineTurn)
	return ok
}
