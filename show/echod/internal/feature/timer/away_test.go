package timer

import (
	"context"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
)

// onItsOwn is a set of timers with its own saved settings, and no ring left over.
func onItsOwn(t *testing.T) *Timers {
	t.Helper()
	useTestState(t)
	clearSaved(t)
	ring.ClearMissed()
	ts := build()
	t.Cleanup(func() {
		quietRing(t, ts)
		ring.ClearMissed()
		clearSaved(t)
	})
	return ts
}

func clearSaved(t *testing.T) {
	t.Helper()
	if err := config.Set().Timers().Foreign(nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Timers().Local(nil); err != nil {
		t.Fatal(err)
	}
}

func quietRing(t *testing.T, ts *Timers) {
	t.Helper()
	ts.Stop()
	for end := time.Now().Add(2 * time.Second); (ts.Ringing() || ring.IsSounding()) && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
}

// restarted is the device started again from what was saved.
func restarted(t *testing.T) *Timers {
	t.Helper()
	ts := build()
	ts.Restore(config.Get())
	t.Cleanup(func() { quietRing(t, ts) })
	return ts
}

func dueAt(t *testing.T, ts *Timers, id string) time.Time {
	t.Helper()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	c := ts.held[id]
	if c == nil {
		t.Fatalf("timer %q is not held", id)
	}
	return c.due()
}

func held(ts *Timers, id string) (Countdown, bool) {
	for _, c := range ts.List(time.Now()) {
		if c.ID == id {
			return c, true
		}
	}
	return Countdown{}, false
}

func heard(kind api.VoiceAssistantTimerEvent, id string, left uint32, active bool) esphome.TimerEvent {
	return esphome.TimerEvent{Type: kind, TimerID: id, Name: id, TotalSeconds: 600, SecondsLeft: left, IsActive: active}
}

const (
	evUpdated   = api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_UPDATED
	evCancelled = api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_CANCELLED
	evFinished  = api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_FINISHED
)

func TestATimerRingsOnTimeWithHomeAssistantAway(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()

	due := dueAt(t, ts, "kettle")
	ts.ripe(due.Add(-time.Second))
	if ts.Ringing() {
		t.Fatal("rang early")
	}
	ts.ripe(due)
	if !ts.Ringing() {
		t.Fatal("did not ring the moment it ran out")
	}
	if !ts.Stop() {
		t.Error("the ring could not be stopped")
	}
}

// With Home Assistant listening, its finishing event is still waited for.
func TestWithHomeAssistantListeningTheEventIsWaitedFor(t *testing.T) {
	ts := onItsOwn(t)
	ts.Keep()
	ts.Event(started("kettle", 600))
	ts.ripe(dueAt(t, ts, "kettle"))
	if ts.Ringing() {
		t.Error("rang without waiting for Home Assistant's event")
	}
}

func TestBackBeforeTheEndRingsOnce(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()
	ts.Keep()

	ts.ripe(dueAt(t, ts, "kettle"))
	if !ts.Ringing() {
		t.Fatal("did not ring")
	}
	quietRing(t, ts)

	ts.Event(heard(evFinished, "kettle", 0, false))
	ts.Event(heard(evUpdated, "kettle", 0, true))
	ts.Event(heard(api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_STARTED, "kettle", 0, true))
	ts.ripe(time.Now().Add(time.Minute))
	if ts.Ringing() {
		t.Error("rang a second time")
	}
	if _, ok := held(ts, "kettle"); ok {
		t.Error("the timer is listed again")
	}
}

func TestBackAfterTheEndDoesNotRingAgain(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()
	ts.ripe(dueAt(t, ts, "kettle"))
	quietRing(t, ts)

	ts.Keep()
	ts.Event(heard(evFinished, "kettle", 0, false))
	if ts.Ringing() {
		t.Error("the late finishing event rang it again")
	}
}

// Home Assistant extended it while the device could not hear: saying so afterwards makes it a timer
// again, and its end rings.
func TestExtendedAfterRingingRingsAtItsNewEnd(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()
	ts.ripe(dueAt(t, ts, "kettle"))
	quietRing(t, ts)

	ts.Keep()
	ts.Event(heard(evUpdated, "kettle", 120, true))
	ts.Event(heard(evFinished, "kettle", 0, false))
	if !ts.Ringing() {
		t.Error("the extended timer's end was silent")
	}
}

func TestChangesAfterReconnectStillWork(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()
	ts.Keep()

	ts.Event(heard(evUpdated, "kettle", 900, true))
	if c, ok := held(ts, "kettle"); !ok || c.Left < 14*time.Minute || c.Away {
		t.Errorf("after an extension: %+v, %v", c, ok)
	}
	if n := len(ts.List(time.Now())); n != 1 {
		t.Errorf("%d entries, want one", n)
	}
	ts.Event(heard(evUpdated, "kettle", 800, false))
	if c, ok := held(ts, "kettle"); !ok || c.Active || c.Left != 800*time.Second {
		t.Errorf("after a pause: %+v, %v", c, ok)
	}
	ts.Event(heard(evCancelled, "kettle", 0, false))
	if _, ok := held(ts, "kettle"); ok {
		t.Error("still held after it was canceled")
	}
	if got := config.Get().Timers.HomeAssistant; len(got) != 0 {
		t.Errorf("still saved: %+v", got)
	}
}

// A restarted Home Assistant knows nothing of the timer and says nothing: it rings here.
func TestHomeAssistantRestartedTheTimerStillRings(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()
	ts.Keep()

	if c, ok := held(ts, "kettle"); !ok || !c.Away {
		t.Fatalf("after reconnect: %+v, %v", c, ok)
	}
	ts.ripe(dueAt(t, ts, "kettle"))
	if !ts.Ringing() {
		t.Error("did not ring")
	}
}

func TestSavedOnlyWhenSomethingChanges(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	got := config.Get().Timers.HomeAssistant
	if len(got) != 1 || got[0].ID != "kettle" || got[0].Finish.IsZero() {
		t.Fatalf("saved %+v", got)
	}
	first := got[0].Finish
	ts.saveForeign()
	ts.ripe(time.Now())
	if again := config.Get().Timers.HomeAssistant[0].Finish; !again.Equal(first) {
		t.Errorf("written again with nothing changed: %v then %v", first, again)
	}
}

func TestADeviceRestartDuringTheOutageKeepsTheTimer(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Away()

	again := restarted(t)
	c, ok := held(again, "kettle")
	if !ok || !c.Away || c.Local || c.Left < 9*time.Minute {
		t.Fatalf("after the restart: %+v, %v", c, ok)
	}
	again.ripe(dueAt(t, again, "kettle"))
	if !again.Ringing() {
		t.Error("did not ring")
	}
	if got := config.Get().Timers.HomeAssistant; len(got) != 0 {
		t.Errorf("still saved after ringing: %+v", got)
	}
}

// A clock that reads 1970 at the start: nothing is decided until it is set.
func TestRestoreWaitsForTheClock(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Event(started("eggs", 600))

	wasNow, wasPoll := wallNow, clockPoll
	set := make(chan struct{})
	wallNow = func() time.Time {
		select {
		case <-set:
			return time.Now()
		default:
			return time.Unix(60, 0)
		}
	}
	clockPoll = time.Millisecond
	t.Cleanup(func() { wallNow, clockPoll = wasNow, wasPoll })

	again := restarted(t)
	if n := len(again.List(time.Now())); n != 0 || again.Ringing() {
		t.Fatalf("decided before the clock was set: %d held, ringing %v", n, again.Ringing())
	}
	// Home Assistant cancels one before the clock is set: it does not come back.
	again.Event(heard(evCancelled, "eggs", 0, false))
	close(set)
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, ok := held(again, "kettle"); ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not restored once the clock was set")
		}
	}
	if _, ok := held(again, "eggs"); ok {
		t.Error("a timer canceled during the wait came back")
	}
}

func TestLongGoneAtStartIsNotedNotRung(t *testing.T) {
	ts := onItsOwn(t)
	now := time.Now()
	ts.restoreForeign([]config.HATimer{
		{ID: "old", Name: "Old", Total: time.Minute, Finish: now.Add(-resumeWithin - time.Minute)},
	}, now)
	if ts.Ringing() {
		t.Error("a timer long gone rang")
	}
	if got := ring.Missing(); len(got) != 1 {
		t.Errorf("missed: %v", got)
	}
}

func TestJustGoneAtStartRings(t *testing.T) {
	ts := onItsOwn(t)
	now := time.Now()
	ts.restoreForeign([]config.HATimer{{ID: "kettle", Name: "Kettle", Total: time.Minute, Finish: now.Add(-time.Second)}}, now)
	if !ts.Ringing() {
		t.Fatal("did not ring")
	}
	quietRing(t, ts)
	ts.Event(heard(evFinished, "kettle", 0, false))
	if ts.Ringing() {
		t.Error("its finishing event rang it again")
	}
}

func TestAPausedTimerIsKeptAndThenLetGo(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(heard(evUpdated, "kettle", 300, false))
	ts.Away()

	again := restarted(t)
	c, ok := held(again, "kettle")
	if !ok || c.Active || c.Left != 5*time.Minute {
		t.Fatalf("after the restart: %+v, %v", c, ok)
	}
	again.ripe(time.Now().Add(pausedKept - time.Minute))
	if _, ok := held(again, "kettle"); !ok {
		t.Fatal("let go too soon")
	}
	again.ripe(time.Now().Add(pausedKept + time.Minute))
	if _, ok := held(again, "kettle"); ok || again.Ringing() {
		t.Errorf("still held %v, ringing %v", ok, again.Ringing())
	}
	if got := config.Get().Timers.HomeAssistant; len(got) != 0 {
		t.Errorf("still saved: %+v", got)
	}
}

// With nothing running the countdown still wakes for the expiry.
func TestRunLetsAPausedTimerGo(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(heard(evUpdated, "kettle", 300, false))
	ts.mu.Lock()
	ts.held["kettle"].at = time.Now().Add(-pausedKept + 50*time.Millisecond)
	ts.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = ts.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	time.Sleep(20 * time.Millisecond)
	ts.Away()

	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, ok := held(ts, "kettle"); !ok {
			return
		}
		if time.Now().After(end) {
			t.Fatal("never let go")
		}
	}
}

func TestStoppedOnTheDeviceWithoutHomeAssistant(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	if ts.Cancel("kettle") {
		t.Fatal("canceled here while Home Assistant holds it")
	}
	ts.Away()
	if !ts.Cancel("kettle") {
		t.Fatal("not canceled")
	}
	if _, ok := held(ts, "kettle"); ok {
		t.Fatal("still held")
	}

	again := restarted(t)
	if _, ok := held(again, "kettle"); ok {
		t.Error("back after a restart")
	}
	again.Keep()
	again.Event(heard(evUpdated, "kettle", 500, true))
	again.Event(heard(evFinished, "kettle", 0, false))
	if _, ok := held(again, "kettle"); ok || again.Ringing() {
		t.Errorf("Home Assistant's word brought it back: held %v, ringing %v", ok, again.Ringing())
	}
	if got := config.Get().Timers.Dismissed; len(got) != 0 {
		t.Errorf("still remembered after it ended there: %+v", got)
	}
}

func TestHomeAssistantIsToldOfOneStoppedHereWhenItIsBack(t *testing.T) {
	ts := onItsOwn(t)
	f := houseWithOurList()
	useHAFake(t, f)
	wasDelay := listSyncDelay
	listSyncDelay = time.Millisecond
	t.Cleanup(func() { listSyncDelay = wasDelay })

	ts.Event(started("kettle", 600))
	ts.Away()
	ts.Cancel("kettle")
	ts.stopDismissed()
	if len(f.calls) != 0 {
		t.Fatalf("called while away: %v", f.calls)
	}
	ts.mu.Lock()
	ts.listening = true
	ts.mu.Unlock()
	ts.stopDismissed()
	if len(f.calls) != 1 || f.calls[0]["timer_id"] != "kettle" {
		t.Errorf("calls: %v", f.calls)
	}
}

func TestForgetClearsWhatIsSaved(t *testing.T) {
	ts := onItsOwn(t)
	ts.Event(started("kettle", 600))
	ts.Event(started("eggs", 600))
	ts.Away()
	ts.Cancel("eggs")
	mine := ts.Start("Pasta", time.Hour)

	ts.Forget()

	got := config.Get().Timers
	if len(got.HomeAssistant) != 0 || len(got.Dismissed) != 0 {
		t.Errorf("still saved: %+v", got)
	}
	if list := ts.List(time.Now()); len(list) != 1 || list[0].ID != mine {
		t.Errorf("held: %+v", list)
	}
}
