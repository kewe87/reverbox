package timer

import (
	"log/slog"
	"slices"
	"strings"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/activity"
	"github.com/HuskerMinion/techo5/echod/internal/feature/ring"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

// Home Assistant's timers when Home Assistant is away.
//
// A timer set by voice is Home Assistant's, but Home Assistant keeps it in memory and a restart of it
// loses it, so while it is away, or after it came back without saying anything of the timer, this device
// is the only place that still knows of it. Such a timer is "unsure": it keeps counting here, rings the
// moment it runs out rather than waiting for a finishing event, and can be stopped on the device. It is
// saved, so it also survives a restart of the device. The next event Home Assistant sends for it makes it
// Home Assistant's again. Ringing once too often is taken over not ringing at all.

// pausedKept is how long an unsure paused timer is kept: nothing else would ever end one Home Assistant
// no longer knows.
const pausedKept = 24 * time.Hour

// Away is called when Home Assistant stops listening: what it holds is kept and no longer counted on to
// be ended by it.
func (t *Timers) Away() {
	t.mu.Lock()
	t.listening = false
	n := 0
	for _, c := range t.held {
		if !c.local {
			c.unsure = true
			n++
		}
	}
	t.mu.Unlock()
	if n > 0 {
		slog.Info("home assistant stopped listening; its timers carry on here", "count", n)
	}
	t.wake()
	t.Changed.Emit(struct{}{})
}

// Forget drops every timer of Home Assistant's, for a device that now belongs to another Home Assistant,
// or to none. Whatever is already ringing carries on.
func (t *Timers) Forget() {
	t.mu.Lock()
	n := 0
	for id, c := range t.held {
		if !c.local {
			delete(t.held, id)
			n++
		}
	}
	t.waitingHA = nil
	clear(t.dismissed)
	t.mu.Unlock()
	t.saveForeign()
	if n == 0 {
		return
	}
	slog.Info("home assistant's timers dropped", "count", n)
	t.show()
	t.publish()
	t.Changed.Emit(struct{}{})
}

// dismiss stops an unsure timer of Home Assistant's on the device. Home Assistant is asked to cancel it
// when it can be, and until the timer would have ended anyway its events for it are passed over.
func (t *Timers) dismiss(id string) bool {
	t.mu.Lock()
	now := time.Now()
	c, ok := t.held[id]
	if !ok || c.local || !c.unsure {
		t.mu.Unlock()
		return false
	}
	until := now.Add(pausedKept)
	if c.active {
		until = now.Add(c.remaining(now) + resumeWithin)
	}
	if t.dismissed == nil {
		t.dismissed = map[string]time.Time{}
	}
	t.dismissed[id] = until
	delete(t.held, id)
	name, listening := c.name, t.listening
	t.mu.Unlock()

	slog.Info("a timer of home assistant's stopped on the device", "id", id, "label", activity.Said(name))
	t.saveForeign()
	if listening {
		safe.Go("timer: stop in Home Assistant", func() { StopHA(id) })
	}
	t.show()
	t.publish()
	t.Changed.Emit(struct{}{})
	return true
}

// stopDismissed asks a Home Assistant that is back to cancel the timers stopped on the device meanwhile.
func (t *Timers) stopDismissed() {
	t.mu.Lock()
	var ids []string
	if t.listening {
		for id := range t.dismissed {
			ids = append(ids, id)
		}
	}
	t.mu.Unlock()
	slices.Sort(ids)
	for _, id := range ids {
		StopHA(id)
	}
}

// dismissedEvent is whether an event is for a timer stopped on the device, which it then keeps stopped:
// one that ends it there lets it go.
func (t *Timers) dismissedEvent(e esphome.TimerEvent) bool {
	now := time.Now()
	t.mu.Lock()
	if clockSet(now) {
		for id, until := range t.dismissed {
			if now.After(until) {
				delete(t.dismissed, id)
			}
		}
	}
	_, ok := t.dismissed[e.TimerID]
	if ok {
		switch e.Type {
		case api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_CANCELLED,
			api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_FINISHED:
			delete(t.dismissed, e.TimerID)
		default:
			if until := now.Add(time.Duration(e.SecondsLeft)*time.Second + resumeWithin); until.After(t.dismissed[e.TimerID]) {
				t.dismissed[e.TimerID] = until
			}
		}
	}
	t.mu.Unlock()
	if ok {
		t.saveForeign()
	}
	return ok
}

// unwait takes a saved timer still waiting for the clock out of the wait, for one Home Assistant has
// since said something about. Call it with the lock held.
func (t *Timers) unwait(id string) {
	t.waitingHA = slices.DeleteFunc(t.waitingHA, func(s config.HATimer) bool { return s.ID == id })
}

// foreign is Home Assistant's timers and the ones stopped here, as they are saved. Call it with the lock
// held.
func (t *Timers) foreign(now time.Time) ([]config.HATimer, []config.DismissedTimer) {
	var list []config.HATimer
	for id, c := range t.held {
		if c.local {
			continue
		}
		s := config.HATimer{ID: id, Name: c.name, Total: c.total}
		if c.active {
			s.Finish = now.Add(c.remaining(now)).Round(0)
		} else {
			s.Left, s.PausedAt = c.left, c.at.Round(0)
		}
		list = append(list, s)
	}
	list = append(list, t.waitingHA...)
	slices.SortFunc(list, func(a, b config.HATimer) int { return strings.Compare(a.ID, b.ID) })

	var gone []config.DismissedTimer
	for id, until := range t.dismissed {
		gone = append(gone, config.DismissedTimer{ID: id, Until: until.Round(0)})
	}
	slices.SortFunc(gone, func(a, b config.DismissedTimer) int { return strings.Compare(a.ID, b.ID) })
	return list, gone
}

// sameTimer is whether a saved timer says what another does; a finish time worked out again differs by a
// little, which is not worth a write.
func sameTimer(a, b config.HATimer) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Total == b.Total && a.Left == b.Left &&
		a.PausedAt.Equal(b.PausedAt) && a.Finish.IsZero() == b.Finish.IsZero() &&
		absDuration(a.Finish.Sub(b.Finish)) < listLeeway
}

func sameDismissed(a, b config.DismissedTimer) bool { return a.ID == b.ID && a.Until.Equal(b.Until) }

// saveForeign writes Home Assistant's timers down, only when they differ from what was written last:
// every write marshals the whole config and fsyncs it.
func (t *Timers) saveForeign() {
	now := time.Now()
	if !clockSet(now) {
		return // a finish time written against 1970 would be long past once the clock is set
	}
	t.mu.Lock()
	list, gone := t.foreign(now)
	if slices.EqualFunc(list, t.savedHA, sameTimer) && slices.EqualFunc(gone, t.savedGone, sameDismissed) {
		t.mu.Unlock()
		return
	}
	t.savedHA, t.savedGone = list, gone
	t.mu.Unlock()
	if err := config.Set().Timers().Foreign(list, gone); err != nil {
		slog.Warn("saving home assistant's timers failed", "err", err)
		t.mu.Lock()
		t.savedHA, t.savedGone = nil, nil
		t.mu.Unlock()
	}
}

// restoreForeign brings back saved timers of Home Assistant's against a clock that can be trusted. They
// are unsure: Home Assistant may have lost or ended them meanwhile.
func (t *Timers) restoreForeign(list []config.HATimer, now time.Time) {
	var resume string
	n := 0
	t.mu.Lock()
	for _, s := range list {
		if _, held := t.held[s.ID]; held {
			continue
		}
		if _, gone := t.dismissed[s.ID]; gone {
			continue
		}
		switch {
		case s.Finish.IsZero():
			if now.Sub(s.PausedAt) > pausedKept {
				continue
			}
			t.held[s.ID] = &timer{name: s.Name, total: s.Total, left: s.Left, at: s.PausedAt, unsure: true}
		case !s.Finish.After(now):
			// The rule for the device's own (restore). Either way its finishing event is not a second ring.
			if now.Sub(s.Finish) <= resumeWithin {
				resume = s.Name
				if resume == "" {
					resume = "Timer"
				}
			} else {
				ring.Missed("timer", s.Name, s.Finish)
			}
			t.endedTheirs(s.ID, now)
			continue
		default:
			t.held[s.ID] = &timer{name: s.Name, total: s.Total, left: s.Finish.Sub(now), at: now, active: true, unsure: true}
		}
		n++
	}
	t.mu.Unlock()

	t.saveForeign()
	if resume != "" {
		slog.Info("ringing a timer that finished as the device was starting", "label", activity.Said(resume))
		t.startRinging(resume)
	}
	if n > 0 {
		slog.Info("home assistant's timers restored", "count", n)
		t.wake()
		t.show()
		t.publish()
		t.Changed.Emit(struct{}{})
	}
}

// untilExpiry is how long until the next unsure paused timer is let go, for a countdown with nothing
// running to wait on.
func (t *Timers) untilExpiry(now time.Time) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var next time.Duration
	found := false
	for _, c := range t.held {
		if c.local || c.active || !c.unsure {
			continue
		}
		d := max(pausedKept-now.Sub(c.at), 0) + time.Millisecond
		if !found || d < next {
			next, found = d, true
		}
	}
	return next, found
}

// expire lets go of unsure paused timers kept longer than pausedKept.
func (t *Timers) expire(now time.Time) {
	t.mu.Lock()
	n := 0
	for id, c := range t.held {
		if !c.local && !c.active && c.unsure && now.Sub(c.at) > pausedKept {
			delete(t.held, id)
			n++
		}
	}
	t.mu.Unlock()
	if n == 0 {
		return
	}
	slog.Info("paused timers of home assistant's let go", "count", n)
	t.saveForeign()
	t.publish()
	t.Changed.Emit(struct{}{})
}

func (t *Timers) wake() {
	select {
	case t.woke <- struct{}{}:
	default:
	}
}
