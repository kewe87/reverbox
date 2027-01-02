package serve

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A panel that comes back (panelresume1, addonapi/panelresume.go). What covers a panel and goes by itself
// does not end the lease's seat: its compositor is stopped through it, as for a dark screen, and the seat
// is kept with the add-on until the panel is offered again and taken, or let go. Kept here under the
// server's mu; the device's side is the display's, which offers it once the screen is free.

// panelResumeFor is how long a covered panel's seat is kept; a variable for the tests.
var panelResumeFor = 30 * time.Minute

type panelResumeState struct {
	want  bool      // the take asked for the panel to come back
	kept  time.Time // until when the seat is kept while the panel is covered; zero for none kept
	offer time.Time // when the open offer lapses; zero for none
}

// comesBack is whether a panel taken back for reason is one that comes back: covered by the device's own
// doing that passes by itself. What a person did, the night and a fault are not.
func comesBack(reason string) bool {
	return reason == addonapi.PanelReasonVoice || reason == addonapi.PanelReasonPreempted
}

// comesBackLocked is comesBack for a: the home view comes back from what a person puts over it and from
// the night as well. It has the clock's place, and the clock is what is up after those. Not when it was
// not drawing, gave the panel up, or is not the home view any more.
func (s *Server) comesBackLocked(a *addon, reason string) bool {
	if comesBack(reason) {
		return true
	}
	switch reason {
	case addonapi.PanelReasonNight, addonapi.PanelReasonGesture, addonapi.PanelReasonButtons, addonapi.PanelReasonDevice:
		return a.grant.ID == s.homeChosen
	}
	return false
}

// PanelSeatKept is whether id's compositor is kept, stopped, for a panel that comes back to it.
func (s *Server) PanelSeatKept(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[id]
	return a != nil && !a.panel.kept.IsZero()
}

// PanelKeptSeat is the add-on whose covered panel waits to come back, or "". The home view is none of
// them: it is offered the panel as that (OfferPanel), and keeps its seat until then.
func (s *Server) PanelKeptSeat() string {
	s.mu.Lock()
	var id string
	var drop []*addon
	now := s.Now()
	for _, a := range s.addons {
		switch p := &a.panel.panelResumeState; {
		case p.kept.IsZero() || a.grant.ID == s.homeChosen:
		case now.After(p.kept) || !p.offer.IsZero() && now.After(p.offer):
			// Kept too long, or an offer nobody answered: the page is over.
			drop = append(drop, a)
		default:
			id = a.grant.ID
		}
	}
	s.mu.Unlock()
	for _, a := range drop {
		s.dropKeptSeat(a)
	}
	return id
}

// OfferResume offers id, whose covered panel waits, the panel again, and says whether an offer went out.
// The display calls it while the screen is free.
func (s *Server) OfferResume(id string) bool {
	inVoice := s.voiceActive()
	s.mu.Lock()
	a := s.addons[id]
	now := s.Now()
	offer := a != nil && id != s.homeChosen && !a.panel.kept.IsZero() && !now.After(a.panel.kept) && a.panel.offer.IsZero() && !inVoice &&
		s.panelOwnerLocked() == "" && s.panelTaking == "" && s.panelReleasing == 0 && s.holdingLocked() == "" && s.greetedLocked(a)
	if offer {
		a.panel.offer = now.Add(addonapi.PanelOfferWindow)
	}
	s.mu.Unlock()
	if offer {
		s.Emit(id, addonapi.EventPanelOffer, addonapi.PanelOffer{WithinMs: int(addonapi.PanelOfferWindow.Milliseconds())})
	}
	return offer
}

// WithdrawResumeOffer takes back an open offer: the screen is not free any more. The next free moment
// brings a new one.
func (s *Server) WithdrawResumeOffer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	for _, a := range s.addons {
		if !a.panel.offer.IsZero() && !now.After(a.panel.offer) {
			a.panel.offer = time.Time{}
		}
	}
}

// resumeOfferedLocked is whether a may answer such an offer with panel.take now.
func resumeOfferedLocked(a *addon, now time.Time) bool {
	return !a.panel.kept.IsZero() && !a.panel.offer.IsZero() && !now.After(a.panel.offer)
}

// endKeptSeat is dropKeptSeat where the add-on does not know of it: it is told that its panel does not
// come back after all.
func (s *Server) endKeptSeat(a *addon, reason string) {
	if s.dropKeptSeat(a) {
		s.Emit(a.grant.ID, addonapi.EventPanelState, addonapi.PanelState{Active: false, Reason: reason})
	}
}

// dropKeptSeat lets go of a's kept seat, and says whether it had one.
func (s *Server) dropKeptSeat(a *addon) bool {
	s.mu.Lock()
	// A take under way uses the seat itself; its own end sorts it out.
	if a.panel.kept.IsZero() || a.panel.active || s.panelTaking == a.grant.ID {
		s.mu.Unlock()
		return false
	}
	seat := a.panel.seat
	a.panel.seat = nil
	a.panel.kept, a.panel.offer = time.Time{}, time.Time{}
	s.mu.Unlock()
	if seat != nil {
		seat.Close()
	}
	return true
}

// forgetSeat closes a seat that a take which came to nothing had woken or made.
func (s *Server) forgetSeat(a *addon, seat *seatServer) {
	if seat == nil {
		return
	}
	s.mu.Lock()
	if a.panel.seat == seat {
		a.panel.seat = nil
		a.panel.kept, a.panel.offer = time.Time{}, time.Time{}
	}
	s.mu.Unlock()
	seat.Close()
}

// dropOtherKeptSeats is another add-on taking the panel: whoever opened it has moved on.
func (s *Server) dropOtherKeptSeats(id string) {
	s.mu.Lock()
	var others []*addon
	for _, a := range s.addons {
		if a.grant.ID != id && !a.panel.kept.IsZero() {
			others = append(others, a)
		}
	}
	s.mu.Unlock()
	for _, a := range others {
		s.endKeptSeat(a, addonapi.PanelReasonPreempted)
	}
}

// keepSeat stops the compositor on seat for a panel that comes back, and says whether it did.
func keepSeat(id string, seat *seatServer) bool {
	if seat == nil {
		return false
	}
	if err := seat.Disable(seatDisableTimeout); err != nil {
		slog.Warn("addon: the covered panel's compositor could not be stopped, so it is not kept", "addon", id, "err", err)
		return false
	}
	return true
}
