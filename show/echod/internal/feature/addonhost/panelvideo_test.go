package addonhost

import (
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

// A panel's sound is the add-on's track, and a picture: it is what a "stop" is meant for once the add-on
// says what it plays, and the add-on is asked to stop.
func TestPanelSoundIsTheAddOnsVideo(t *testing.T) {
	arb := &speaker.Arbiter{}
	p := &trackPlayer{arb: arb, station: &otherMusic{}}
	op, ot := devicePlayer, speakerTop
	devicePlayer = func() nowPlayingPlayer { return p }
	speakerTop = func() any { return arb.Playing() }
	oa, od, or := attachPanelAudio, detachPanelAudio, resumePanelAudio
	attachPanelAudio = func(pa *panelAudio) { arb.Took(pa) }
	detachPanelAudio = func(pa *panelAudio) { arb.Gave(pa) }
	resumePanelAudio = func(*panelAudio) {}
	t.Cleanup(func() {
		devicePlayer, speakerTop = op, ot
		attachPanelAudio, detachPanelAudio, resumePanelAudio = oa, od, or
	})

	h := &Host{tracks: map[string]*track{}, srv: serve.New(t.TempDir(), nil, func(uint32) bool { return true }),
		names: func() map[string]string { return map[string]string{"tube": "Tube"} }}
	asked := make(chan string, 4)
	c := h.track("tube")
	c.ask = func(command string) bool { asked <- command; return true }

	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&panelBridge{host: h}).AudioStream(context.Background(), "tube", r)
	}()
	stop := make(chan struct{})
	fed := make(chan struct{})
	go func() {
		defer close(fed)
		buf := make([]byte, 960*4)
		for i := 0; i < len(buf); i += 2 {
			binary.LittleEndian.PutUint16(buf[i:], 8000)
		}
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				if _, err := w.Write(buf); err != nil {
					return
				}
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		w.Close()
		<-fed
		<-done
		h.dropTrack("tube")
	})

	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(rigWait); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	until("the panel's sound never took the speaker", c.heard)
	if h.panelVideo() != nil {
		t.Fatal("a picture to stop before the add-on said what it plays")
	}
	if err := h.nowPlaying("tube", addonapi.NowPlaying{Title: "clip", Playing: true}); err != nil {
		t.Fatal(err)
	}
	until("the add-on's track is no video to stop", func() bool { return h.panelVideo() == c })
	// Paused by the add-on itself, on the screen: a "stop" is not meant for it.
	if err := h.nowPlaying("tube", addonapi.NowPlaying{Title: "clip"}); err != nil {
		t.Fatal(err)
	}
	if h.panelVideo() != nil {
		t.Fatal("a paused picture that nothing covers is still one to stop")
	}
	if err := h.nowPlaying("tube", addonapi.NowPlaying{Title: "clip", Playing: true}); err != nil {
		t.Fatal(err)
	}
	until("playing again, and no video to stop", func() bool { return h.panelVideo() == c })
	h.stopPanelVideo()
	select {
	case command := <-asked:
		if command != addonapi.TransportStop {
			t.Fatalf("asked %q, want stop", command)
		}
	case <-time.After(rigWait):
		t.Fatal("the add-on was not asked to stop")
	}
	until("still a video after its stop", func() bool { return h.panelVideo() == nil })
}
