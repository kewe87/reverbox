package serve

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Home views (panelhome1, addonapi/panelhome.go): the add-on the owner chose as the home screen is
// offered the panel whenever the display says the screen is free, and may answer each offer with one
// panel.take. The display decides when the screen is free and when it is needed again; what is kept here
// is whose turn it is, whether a person put the view away, and how often an offer came to nothing.

const (
	// panelHomeRetry is the wait after the first failure, an offer not answered, a take that failed, or a
	// view that went away or never drew; each one after doubles it, up to panelHomeRetryMost. The add-on's
	// own process coming back after a crash is not a new start: it finds the count where it was.
	panelHomeRetry = 10 * time.Second
	// panelHomeRetryMost is the longest wait, so that a view that recovers is back without the device
	// being started anew.
	panelHomeRetryMost = 10 * time.Minute
	// panelHomeForget is how long after the last wait has ended without a failure has the earlier ones
	// forgotten.
	panelHomeForget = 10 * time.Minute
	// panelHomeBusyWait is the wait after a take the device was too busy for, which is no failure.
	panelHomeBusyWait = 5 * time.Second
)

// panelHomeState is one add-on's offers, under the server's mu.
type panelHomeState struct {
	until time.Time // when the open offer lapses; zero for none
	next  time.Time // no offer before this
	fails int
	since time.Time // when its panel lease began

	forShow    bool // the last offer was made for something to show (OfferPanelFor)
	broughtFor bool // the panel lease answers such an offer

	dark homeDarkState // on a dark screen, and waited for (paneldark.go)
}

// SetPanelHome says which add-on is chosen as the home screen ("" for none). One no longer chosen gives
// the panel back at once.
func (s *Server) SetPanelHome(id string) {
	s.mu.Lock()
	was := s.homeChosen
	if was == id {
		s.mu.Unlock()
		return
	}
	s.homeChosen, s.homeLeft = id, false
	old := s.addons[was]
	if old != nil {
		old.home.until = time.Time{}
	}
	give := was != "" && (s.panelOwnerLocked() == was || s.panelTaking == was)
	s.mu.Unlock()
	if give {
		s.ReleasePanel(was, addonapi.PanelReasonUnchosen)
	} else if old != nil {
		s.endKeptSeat(old, addonapi.PanelReasonUnchosen)
	}
	s.syncAwake()
}

// PanelHome is the id of the add-on that owns the panel as the home screen, or "" when none does.
// However it took the panel, the add-on chosen as the home screen has it as that.
func (s *Server) PanelHome() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.panelHomeLocked()
}

func (s *Server) panelHomeLocked() string {
	if owner := s.panelOwnerLocked(); owner != "" && owner == s.homeChosen {
		return owner
	}
	return ""
}

// OfferPanel offers the panel to id, the add-on chosen as the home screen, and says whether an offer went
// out. The display calls it for as long as the screen is free; one offer is open at a time. untouched is
// the screen not having been touched for a while, which is what it takes after a person put a view away.
func (s *Server) OfferPanel(id string, untouched bool) bool {
	return s.offerPanel(id, untouched, false, false)
}

// OfferPanelFor is OfferPanel for something the home view is to show in the device's place: it goes out
// during a voice turn too. A view brought up this way and not answering the first panel.keep in time is no
// failure of the view, since it may still be starting.
func (s *Server) OfferPanelFor(id string, untouched bool) bool {
	return s.offerPanel(id, untouched, true, false)
}

func (s *Server) offerPanel(id string, untouched, forShow, dark bool) bool {
	inVoice := s.voiceActive()
	s.mu.Lock()
	now := s.Now()
	a := s.addons[id]
	if a == nil || id != s.homeChosen || s.panel == nil ||
		!a.grant.Has(addonapi.CapPanel) || !a.grant.Has(addonapi.CapPanelHome) {
		s.mu.Unlock()
		return false
	}
	s.homeLapseLocked(a, now)
	taken := s.panelOwnerLocked() != "" || s.panelTaking != "" || s.panelReleasing > 0 || s.holdingLocked() != ""
	if untouched && !taken {
		s.homeLeft = false
	}
	next, left := a.home.next, s.homeLeft
	if dark {
		next, left = a.home.dark.next, false
	}
	offer := !taken && (forShow || !inVoice) && !left && a.home.until.IsZero() &&
		!now.Before(next) && s.greetedLocked(a) && !s.otherAskedLocked(a, now, inVoice)
	if offer {
		a.home.until, a.home.forShow, a.home.dark.offer = now.Add(addonapi.PanelOfferWindow), forShow, dark
	}
	s.mu.Unlock()
	if offer {
		s.Emit(id, addonapi.EventPanelOffer, addonapi.PanelOffer{WithinMs: int(addonapi.PanelOfferWindow.Milliseconds())})
	}
	return offer
}

// WithdrawPanelOffer takes back an open offer: the screen is not free any more. It is no failure of the
// add-on's, and the next free moment brings a new one.
func (s *Server) WithdrawPanelOffer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.addons[s.homeChosen]; a != nil {
		s.homeLapseLocked(a, s.Now())
		a.home.until = time.Time{}
	}
}

// PanelTakingOffered is whether id is midway through a panel.take that only an offer allowed: nobody at
// the device or in Home Assistant asked for it.
func (s *Server) PanelTakingOffered(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id != "" && s.panelTaking == id && s.panelTakingOffer
}

// homeOfferedLocked is whether a may answer an offer with panel.take now.
func (s *Server) homeOfferedLocked(a *addon, now time.Time) bool {
	return a.grant.ID == s.homeChosen && a.grant.Has(addonapi.CapPanelHome) && !a.home.until.IsZero() && !now.After(a.home.until)
}

// homeLapseLocked counts an offer nobody answered in time.
func (s *Server) homeLapseLocked(a *addon, now time.Time) {
	if a.home.until.IsZero() || !now.After(a.home.until) {
		return
	}
	a.home.until = time.Time{}
	s.homeOfferFailedLocked(a, now, "it did not answer the offer")
}

// homeOfferFailedLocked counts an offer that came to nothing where it was made, on a dark screen or a lit one.
func (s *Server) homeOfferFailedLocked(a *addon, now time.Time, why string) {
	if a.home.dark.offer {
		s.homeDarkFailedLocked(a, now, why)
		return
	}
	s.homeFailedLocked(a, now, why)
}

func (s *Server) homeFailedLocked(a *addon, now time.Time, why string) {
	a.home.fails, a.home.next = homeBackoff(a.home.fails, a.home.next, now)
	slog.Warn("addon: the home view did not come up", "addon", a.grant.ID, "why", why, "failures", a.home.fails,
		"wait", a.home.next.Sub(now))
}

// homeBackoff is one more failure after fails, whose wait ended at next: how many there are now, and when
// the next wait ends.
func homeBackoff(fails int, next, now time.Time) (int, time.Time) {
	if !next.IsZero() && now.Sub(next) >= panelHomeForget {
		fails = 0
	}
	fails++
	// The shift stays small however long a view goes on failing; 10s<<6 is past the longest wait.
	return fails, now.Add(min(panelHomeRetry<<min(fails-1, 6), panelHomeRetryMost))
}

// homeTakenLocked is a having got the panel, by an offer or a person: no offer is open any more.
func (s *Server) homeTakenLocked(a *addon, now time.Time) {
	a.home.since = now
	a.home.broughtFor, a.home.forShow = a.home.forShow, false
	if h := s.addons[s.homeChosen]; h != nil {
		h.home.until = time.Time{}
	}
	if a.grant.ID == s.homeChosen {
		s.homeLeft = false
	}
}

// homeTakeFailedLocked is an offered panel.take having come to nothing. Busy is the device's doing, not
// the add-on's.
func (s *Server) homeTakeFailedLocked(a *addon, now time.Time, err error) {
	a.home.until = time.Time{}
	if addonapi.CodeOf(err) == addonapi.CodeBusy {
		if a.home.dark.offer {
			a.home.dark.next = now.Add(panelHomeBusyWait)
		} else {
			a.home.next = now.Add(panelHomeBusyWait)
		}
		return
	}
	s.homeOfferFailedLocked(a, now, err.Error())
}

// homeEndedLocked is a's panel lease ending for reason.
func (s *Server) homeEndedLocked(a *addon, reason string, now time.Time) {
	if a.grant.ID != s.homeChosen {
		return // an add-on opened by hand: the home view is what it is left for
	}
	switch reason {
	case addonapi.PanelReasonGesture, addonapi.PanelReasonButtons, addonapi.PanelReasonDevice, addonapi.PanelReasonAddon:
		// Put away by a person, or by the add-on, most likely for one: the clock stays for a while.
		s.homeLeft = true
	}
	switch {
	case reason == addonapi.PanelReasonStalled:
		s.homeFailedLocked(a, now, "it had the screen and drew nothing")
	case reason == addonapi.PanelReasonAddon && now.Sub(a.home.since) < addonapi.PanelOfferWindow:
		s.homeFailedLocked(a, now, "it gave the screen back at once")
	}
}

// homeDroppedLocked is a's last connection gone, with the panel or an open offer in its hands: it crashed.
func (s *Server) homeDroppedLocked(a *addon, now time.Time) {
	switch {
	case a.grant.ID != s.homeChosen:
	case a.panel.active:
		if a.panel.seat != nil && a.panel.seat.screenOut() {
			s.homeDarkFailedLocked(a, now, "it went away with the screen")
		} else {
			s.homeFailedLocked(a, now, "it went away with the screen")
		}
	case !a.home.until.IsZero():
		a.home.until = time.Time{}
		s.homeOfferFailedLocked(a, now, "it went away with an offer open")
	}
}

// homeYields gives the panel back from the home view for another add-on, a, that a person asked for: the
// home view has the clock's place, and the clock makes way for that too.
func (s *Server) homeYields(a *addon, asked func(now time.Time) bool) {
	s.mu.Lock()
	home := s.panelHomeLocked()
	yields := home != "" && home != a.grant.ID && asked(s.Now())
	s.mu.Unlock()
	if yields {
		s.ReleasePanel(home, addonapi.PanelReasonPreempted)
	}
}

// otherAskedLocked is whether a person just asked something of another add-on that has a screen: it has
// its moment to bring it up before the home view takes it.
func (s *Server) otherAskedLocked(a *addon, now time.Time, inVoice bool) bool {
	for _, o := range s.addons {
		if o != a && (o.screen.askedOpen(now, inVoice) || o.screen.ownAskedOpen(now, inVoice)) {
			return true
		}
	}
	return false
}

func (s *Server) greetedLocked(a *addon) bool {
	for c := range a.conns {
		if c.greeted() {
			return true
		}
	}
	return false
}
