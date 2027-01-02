//go:build reverbox && !dot && !spot && !panel

package display

import (
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/internal/feature/presence"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The browser view and the dark screen (homeview_dark_reverbox.go). standingHost stands in front of the
// server for the compositor these tests have none of.
type standingHost struct {
	*addonhost.Host
	dark  bool // what the view was last told
	told  int
	drawn atomic.Bool
}

func (h *standingHost) PausePanel(_ string, pause bool) bool {
	h.dark, h.told = pause, h.told+1
	h.drawn.Store(false)
	return true
}
func (h *standingHost) PanelDrawn(string) bool { return h.drawn.Load() }

// darkDisplay is keepDisplay with the panel given back and the screen out, counting empty pages.
func darkDisplay(t *testing.T) (*keepRig, *standingHost, *int) {
	t.Helper()
	resetAway(t)
	r := keepDisplay(t)
	r.srv.ReleasePanel("wall", addonapi.PanelReasonPreempted)
	h := &standingHost{Host: addonhost.Over(r.srv)}
	addonHost = func() screenHost { return h }
	r.d.r = newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	n, old := 0, paintGround
	t.Cleanup(func() { paintGround = old })
	paintGround = func(*Display) { n++ }
	r.off()
	r.untouched()
	return r, h, &n
}

// untouched forgets that giving the panel back counted as a touch.
func (r *keepRig) untouched() {
	r.d.mu.Lock()
	r.d.touchedAt = time.Now().Add(-time.Hour)
	r.d.mu.Unlock()
}

// whole is a frame as the display runs it, all of it.
func (r *keepRig) whole() time.Duration { return r.d.frame() }

// A device that starts with its screen out has the view load behind it; the screen stays dark, and the
// view is told to stand still. A word brings it up with no page of the device's own and no start picture
// before it, lit only over the view's picture.
func TestTheViewLoadsOnADarkScreenAndIsThereAtAWord(t *testing.T) {
	r, h, painted := darkDisplay(t)
	r.d.booting, r.d.started = true, time.Now()
	if r.whole(); r.srv.PanelTaking() != "" || *painted != 1 {
		t.Fatalf("the start picture is still there: painted over %d times", *painted)
	}
	r.d.started = time.Now().Add(-noHomeAssistantWait)
	if wait := r.whole(); wait > panelHomeLook {
		t.Errorf("looked at again after %s", wait)
	}
	r.starting()
	if r.whole(); r.d.lit() || !h.dark {
		t.Fatalf("lit %v, the view told of the dark %v", r.d.lit(), h.dark)
	}
	if got := r.srv.PanelOwner(); got != "wall" {
		t.Fatalf("the panel is %q's", got)
	}
	r.drawn()
	if wait := r.whole(); wait < time.Second {
		t.Errorf("a view that stands still is looked at every %s", wait)
	}

	*painted = 0
	r.say("listening")
	r.whole()
	if !r.d.lit() || h.dark {
		t.Fatalf("after the word: lit %v, the view still told of the dark %v", r.d.lit(), h.dark)
	}
	if !r.d.panelLightHeld() {
		t.Error("the light does not wait for the view's picture")
	}
	h.drawn.Store(true)
	eventuallyNot(t, "the light held, though its picture is there", r.d.panelLightHeld)
	r.answer(r.asked())
	for range 3 {
		r.whole()
	}
	if r.srv.PanelOwner() != "wall" || *painted != 0 || r.d.booting {
		t.Errorf("the panel is %q's, %d empty pages, splash %v", r.srv.PanelOwner(), *painted, r.d.booting)
	}
	r.over()
	r.whole()
	if r.whole(); r.d.lit() || !h.dark {
		t.Errorf("after the turn: lit %v, standing still %v", r.d.lit(), h.dark)
	}
}

func eventuallyNot(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(addonapi.PanelDrawnWithin / 2); f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// The light waits for a picture that does not come no longer than PanelDrawnWithin.
func TestTheLightDoesNotWaitForEver(t *testing.T) {
	r, _, _ := darkDisplay(t)
	r.whole()
	r.starting()
	r.whole()
	began := time.Now()
	r.d.apply(true, 60, false)
	for r.d.panelLightHeld() {
		time.Sleep(10 * time.Millisecond)
	}
	if took := time.Since(began); took < addonapi.PanelDrawnWithin-50*time.Millisecond || took > addonapi.PanelDrawnWithin+time.Second {
		t.Errorf("the light waited %s", took)
	}
}

// On a lit screen the view is never told to stand still.
func TestALitScreenNeverStopsTheView(t *testing.T) {
	r, h, _ := darkDisplay(t)
	r.d.apply(true, 60, false)
	r.d.panelHomeBegin()
	r.d.panelHomeOffer(time.Now(), true)
	r.offered()
	for _, phase := range []string{"idle", "listening", "replying", "idle"} {
		r.say(phase)
		r.whole()
	}
	if h.told != 0 {
		t.Errorf("told of a dark screen %d times", h.told)
	}
}

// A word while the view is still loading, or not even up, has an empty page until the view is there; the
// answer's words, over by then, are not the device's to show either.
func TestAWordWhileTheViewLoads(t *testing.T) {
	r, _, painted := darkDisplay(t)
	r.whole()
	// Its offer is on its way, and somebody speaks.
	r.say("listening")
	wait := r.whole()
	if !r.d.lit() || *painted != 1 || wait > panelHomeLook {
		t.Fatalf("lit %v, %d empty pages, the next frame in %s", r.d.lit(), *painted, wait)
	}
	if !r.d.homeViewHasScreen() {
		t.Error("a page of the device's would open over it")
	}
	r.d.changed(voice.State{Phase: "idle", Heard: "hello", Reply: "Hello."})
	r.srv.Voice(addonapi.VoiceEvent{State: addonapi.VoiceIdle})
	// Without the turn the screen goes out again; a touch keeps it.
	r.d.mu.Lock()
	r.d.touchedAt = time.Now().Add(time.Second)
	r.d.mu.Unlock()
	if r.whole(); *painted != 1 || !r.d.addon.panel.home.awaited.Load() {
		t.Errorf("the answer's words are on the device's own page: %d empty pages", *painted)
	}
	r.offered()
	r.say("listening")
	r.whole()
	r.answer(r.asked())
	r.advance(time.Minute)
	if r.whole(); r.srv.PanelOwner() != "wall" || r.d.addon.panel.home.awaited.Load() {
		t.Error("the view is not up")
	}
}

// The view has the panel but no page yet: it is waited for, and the device draws only once that was in
// vain, at once the next time.
func TestAViewThatNeverComesLeavesItToTheDevice(t *testing.T) {
	r, _, _ := darkDisplay(t)
	r.whole()
	r.starting()
	r.whole()
	r.say("listening")
	r.whole()
	r.asked()
	r.advance(addonapi.PanelReadyWithin - time.Second)
	if r.whole(); r.srv.PanelOwner() != "wall" {
		t.Fatal("the panel was taken from a view still loading")
	}
	r.advance(2 * time.Second)
	if r.frame("listening") || r.srv.PanelOwner() != "" {
		t.Fatal("waited for without an end")
	}
	view := voice.State{Phase: "listening"}
	if r.d.panelAwaitedFrame(time.Now(), view, time.Now()) != 0 {
		t.Error("an empty page after the wait")
	}
	r.over()
	r.frame("idle")
	r.say("listening")
	r.frame("listening")
	if r.d.panelAwaitedFrame(time.Now(), view, time.Now()) != 0 {
		t.Error("the next turn waits all over again")
	}
}

// With Standard the device's own page is there at once.
func TestStandardWaitsForNothing(t *testing.T) {
	r, _, _ := darkDisplay(t)
	homeViewSetting().sel.OnCommand(homeViewStandardLabel)
	if r.whole(); r.srv.PanelTaking() != "" {
		t.Error("the panel is being taken")
	}
	r.noOffer()
	r.say("listening")
	if r.d.panelAwaitedFrame(time.Now(), voice.State{Phase: "listening"}, time.Now()) != 0 {
		t.Error("an empty page")
	}
}

// An alarm, a timer, the doorbell and the rest are seen whatever the view is doing: loading, standing still
// without an answer, or not there. The device has its own page up within the second a view has to answer.
func TestEverythingElseIsSeenInEachState(t *testing.T) {
	states := map[string]func(r *keepRig){
		"not there": func(r *keepRig) { r.whole() },
		"loading": func(r *keepRig) {
			r.whole()
			r.starting()
			r.whole()
		},
		"standing still": func(r *keepRig) {
			r.whole()
			r.offered()
			r.whole()
		},
		"loading, spoken to": func(r *keepRig) {
			r.whole()
			r.starting()
			r.whole()
			r.say("listening")
			r.whole()
		},
	}
	for state, set := range states {
		for _, o := range keepOccasions {
			if o.item.What == addonapi.KeepVoice {
				continue
			}
			t.Run(state+", "+o.name, func(t *testing.T) {
				r, _, _ := darkDisplay(t)
				set(r)
				o.up(r)
				phase := r.d.view.Phase
				r.frame(phase)
				if !r.d.lit() {
					t.Fatal("dark")
				}
				r.advance(addonapi.PanelKeepWithin + time.Millisecond)
				if r.frame(phase) || r.srv.PanelOwner() != "" {
					t.Fatal("still the view's, which says nothing")
				}
				if r.d.panelAwaitedFrame(time.Now(), r.d.view, time.Now()) != 0 {
					t.Error("an empty page over it")
				}
			})
		}
	}
}

// What a browser view that is loading must never cover: a question asked at the device, and the settings.
func TestNoEmptyPageOverTheSettings(t *testing.T) {
	r, _, _ := darkDisplay(t)
	r.d.apply(true, 60, false)
	r.say("listening")
	r.d.sheet = true
	if r.d.panelAwaitedFrame(time.Now(), voice.State{Phase: "listening"}, time.Now()) != 0 {
		t.Error("an empty page over the settings")
	}
	r.d.sheet = false
	if r.d.panelAwaitedFrame(time.Now(), voice.State{Phase: "listening"}, time.Now()) == 0 {
		t.Error("not waited for with them closed")
	}
}

// At night the screen goes out under the view, which keeps the panel and stands still, and it is lit over
// the same view when the night is over.
func TestTheNightPutsTheScreenOutUnderTheView(t *testing.T) {
	r, h, _ := darkDisplay(t)
	r.d.apply(true, 60, false)
	r.d.panelHomeBegin()
	r.d.panelHomeOffer(time.Now(), true)
	r.offered()
	nightNowOn(t, true)
	t.Cleanup(func() { nightNowOn(t, false) })
	r.untouched()
	r.whole()
	if r.whole(); r.d.lit() || !h.dark || r.srv.PanelOwner() != "wall" {
		t.Fatalf("lit %v, standing still %v, the panel %q's", r.d.lit(), h.dark, r.srv.PanelOwner())
	}
	nightNowOn(t, false)
	r.whole()
	if r.whole(); !r.d.lit() || h.dark || r.srv.PanelOwner() != "wall" {
		t.Errorf("after it: lit %v, standing still %v, the panel %q's", r.d.lit(), h.dark, r.srv.PanelOwner())
	}
}

// Somebody coming near has the same view, without the clock in between.
func TestSomebodyComingNearHasTheSameView(t *testing.T) {
	r, h, painted := darkDisplay(t)
	r.whole()
	r.offered()
	r.whole()
	*painted = 0
	awayDark.mu.Lock()
	awayDark.dark, awayDark.why = true, presence.Nothing
	awayDark.mu.Unlock()
	r.d.lightFromRoom(false)
	r.whole()
	if !r.d.lit() || h.dark || r.srv.PanelOwner() != "wall" || *painted != 0 {
		t.Errorf("lit %v, standing still %v, the panel %q's, %d empty pages", r.d.lit(), h.dark, r.srv.PanelOwner(), *painted)
	}
}

// A notification that rings until it is answered at the device is nothing to load a view under.
func TestNoOfferInTheDarkUnderAQuestion(t *testing.T) {
	r, _, _ := darkDisplay(t)
	r.card.Title, r.card.Message, r.card.Critical = "Smoke", "Kitchen", true
	if r.d.panelDarkOffer(time.Now()) == 0 {
		t.Error("not looked at again")
	}
	r.noOffer()
}
