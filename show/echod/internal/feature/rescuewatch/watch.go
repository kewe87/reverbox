//go:build linux

package rescuewatch

import (
	"context"
	"log/slog"
	"time"
)

const (
	// after is how long a device goes without Wi-Fi before it goes into its rescue system.
	after = 15 * time.Minute

	// every is how often it looks.
	every = 30 * time.Second

	// alarmAhead is how long before an alarm the device stays where it is: the rescue system rings none, and
	// with the network still gone it would not be back in time.
	alarmAhead = 12 * time.Hour

	// steady is how long a device is on a network before it is taken to be back: the rescue system's
	// count of returns that did not help starts over then.
	steady = 5 * time.Minute

	// heard is how long the announcement has before the restart.
	heard = 6 * time.Second
)

// watch is what the watcher needs of the device, and what it has seen so far.
type watch struct {
	now    func() time.Time
	online func(context.Context) bool
	// wanted is the setting: whether the device goes there by itself at all.
	wanted func() bool
	// held is what a restart now would cut off, "" for nothing.
	held func() string
	// ready is whether there is a rescue system to go to, one that comes back by itself.
	ready    func(context.Context) error
	announce func()
	enter    func(context.Context) error
	forget   func() error // the count of returns
	wait     time.Duration

	off, on      time.Time // without a network, and nothing holding it off, since; on a network since
	forgot, told bool
}

// stays is why the device does not go there now, "" for nothing.
func (w *watch) stays() string {
	if !w.wanted() {
		return "switched off"
	}
	return w.held()
}

// alarmSoon is whether an alarm rings within alarmAhead of now. A clock not yet set says nothing about that.
func alarmSoon(next, now time.Time) bool {
	return now.Year() >= 2020 && !next.IsZero() && !next.After(now.Add(alarmAhead))
}

// look is one look at the device, and going into the rescue system when it is time.
func (w *watch) look(ctx context.Context) {
	now := w.now()
	if w.online(ctx) {
		w.off, w.told = time.Time{}, false
		if w.on.IsZero() {
			w.on = now
		}
		if !w.forgot && now.Sub(w.on) >= steady {
			if err := w.forget(); err != nil {
				slog.Warn("rescuewatch: the rescue system's count of returns is kept", "err", err)
				return
			}
			w.forgot = true
		}
		return
	}
	w.on, w.forgot = time.Time{}, false
	if w.off.IsZero() {
		w.off = now
	}
	// Whatever holds it off starts the time over: a network somebody just gave has the time to come up, and
	// nobody finds the device gone a moment after their music ended.
	if w.stays() != "" {
		w.off = now
		return
	}
	if now.Sub(w.off) < after {
		return
	}
	if err := w.ready(ctx); err != nil {
		if !w.told {
			slog.Info("rescuewatch: no Wi-Fi, and no rescue system to go to", "err", err)
			w.told = true
		}
		return
	}
	slog.Warn("rescuewatch: no Wi-Fi for too long, going into the rescue system", "since", w.off)
	w.announce()
	select {
	case <-ctx.Done():
		return
	case <-time.After(w.wait):
	}
	if w.online(ctx) {
		return
	}
	// Should the device still be here after this, or something have begun while it was said, another quarter of
	// an hour goes by first.
	w.off = w.now()
	if why := w.stays(); why != "" {
		slog.Info("rescuewatch: not going after all", "why", why)
		return
	}
	if err := w.enter(ctx); err != nil {
		slog.Warn("rescuewatch: the rescue system could not be started", "err", err)
	}
}
