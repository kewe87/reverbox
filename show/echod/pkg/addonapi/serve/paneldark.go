package serve

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view on a dark screen (paneldark1, addonapi/paneldark.go): it is offered the panel there to load
// its page, is told when the screen is out and when it is lit, and says when its picture is there.

// panelDarkState is a lease's, under the server's mu.
type panelDarkState struct {
	dark  bool      // the add-on was last told that the screen is out
	lit   time.Time // when it was last told that the screen is lit again; zero for not in this lease
	says  bool      // it has said panel.drawn: it knows the level, and its page is loaded
	drawn bool      // it has said so since the screen was last lit
}

// homeDarkState is an add-on's offers and waits on and after a dark screen, under the server's mu.
type homeDarkState struct {
	offer bool      // the last offer was made on a dark screen
	fails int       // what came to nothing there
	next  time.Time // no offer there before this

	waits, asked time.Time // since when something waits for the view to be ready, and when that was last asked
	slow         bool      // it was waited for in vain, and has not been ready since
}

// panelGiveUp is how many failures in a row have the device no longer wait for a view.
const panelGiveUp = 2

// panelAskedLately is how long after the last ask the next one begins a new wait.
const panelAskedLately = 5 * time.Second

func init() {
	needs[addonapi.OpPanelDrawn] = addonapi.CapPanelHome
}

// OfferPanelDark is OfferPanel on a dark screen, for the view to load its page and then stand still. What
// comes to nothing there has waits of its own, doubled each time as on a lit screen, and does not keep the
// view from being offered the panel once somebody lights the screen. That a person put the view away does
// not count: nobody is looking.
func (s *Server) OfferPanelDark(id string) bool {
	return s.offerPanel(id, false, false, true)
}

// homeDarkFailedLocked is an offer on a dark screen, or a lease on one, having come to nothing.
func (s *Server) homeDarkFailedLocked(a *addon, now time.Time, why string) {
	d := &a.home.dark
	d.fails, d.next = homeBackoff(d.fails, d.next, now)
	slog.Warn("addon: the home view did not load on the dark screen", "addon", a.grant.ID, "why", why,
		"failures", d.fails, "wait", d.next.Sub(now))
}

// drawnOp is panel.drawn.
func (s *Server) drawnOp(a *addon, req addonapi.Request) (any, error) {
	if err := args(req, &addonapi.None{}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if a.grant.ID != s.homeChosen || !a.panel.active {
		s.mu.Unlock()
		return nil, addonapi.Errorf(addonapi.CodeDenied, "only the home view that has the panel says it is drawn")
	}
	first := !a.panel.says
	a.panel.says, a.panel.drawn = true, true
	a.home.dark.waits, a.home.dark.slow = time.Time{}, false
	since := s.Now().Sub(a.home.since)
	seat, dark := a.panel.seat, a.panel.dark
	s.mu.Unlock()
	if first {
		slog.Info("addon: the home view is ready", "addon", a.grant.ID, "after", since.Round(time.Millisecond), "dark", dark)
	}
	if dark && seat != nil {
		seat.darkRest()
	}
	return nil, nil
}

// PanelDrawn is whether nothing is to be waited for before the screen is lit over id: its page has been
// drawn since the screen was last out, or it is none that says so.
func (s *Server) PanelDrawn(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[id]
	return a == nil || !a.panel.active || !a.panel.says || a.panel.drawn
}

// PanelAwaited is whether id, the home view, is to come up for what it is to show in the device's place
// and is worth waiting for: it is not ready yet, nobody put it away, it has not failed, and it has not been
// waited for PanelReadyWithin. Once it has, nothing waits for it again until it has been ready.
func (s *Server) PanelAwaited(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[id]
	if a == nil || id != s.homeChosen || !a.grant.Has(addonapi.CapPanelKeep) {
		return false
	}
	return s.homeAwaitedLocked(a, s.Now())
}

func (s *Server) homeAwaitedLocked(a *addon, now time.Time) bool {
	d := &a.home.dark
	ready := a.panel.active && (a.panel.says || a.keep.ok > 0)
	if ready || s.homeLeft || d.slow || d.fails >= panelGiveUp || a.home.fails >= panelGiveUp {
		return false
	}
	if d.waits.IsZero() || now.Sub(d.asked) > panelAskedLately {
		d.waits = now
	}
	d.asked = now
	since := d.waits
	if a.panel.active && a.home.since.Before(since) {
		since = a.home.since // it has been loading for a while already
	}
	if now.Sub(since) < addonapi.PanelReadyWithin {
		return true
	}
	d.slow = true
	slog.Warn("addon: the home view is not ready; the device shows what is up itself", "addon", a.grant.ID,
		"after", now.Sub(since).Round(time.Second))
	return false
}

// tellDark tells id that the screen went out or is lit again, where it was not told so already.
func (s *Server) tellDark(a *addon, dark bool) {
	s.mu.Lock()
	tell := a.panel.active && a.panel.dark != dark && s.homeChosen != "" && a.grant.ID == s.homeChosen
	if tell {
		a.panel.dark = dark
		if !dark {
			a.panel.lit, a.panel.drawn = s.Now(), false
		}
	}
	id := a.grant.ID
	s.mu.Unlock()
	if tell {
		s.Emit(id, addonapi.EventPanelDark, addonapi.PanelDark{Dark: dark})
	}
}
