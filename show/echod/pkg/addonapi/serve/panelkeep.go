package serve

import (
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view keeping the screen (panelkeep1, addonapi/panelkeep.go). The display says each frame what is
// up that the view claimed; kept here is what was last asked of the add-on and whether it answered.

// panelKeepState is one add-on's, under the server's mu.
type panelKeepState struct {
	claim []string            // what the last panel.take named
	show  []addonapi.KeptItem // what was last asked
	seq   uint64
	since uint64    // the first seq that asked for show as it is
	ok    uint64    // the last seq the add-on confirmed
	sent  time.Time // when
	waits time.Time // since when an ask has been unanswered; zero for none
}

func init() {
	needs[addonapi.OpPanelKept] = addonapi.CapPanelKeep
	needs[addonapi.OpPanelAct] = addonapi.CapPanelKeep
}

// keepOp is panel.kept and panel.act.
func (s *Server) keepOp(a *addon, req addonapi.Request) (any, error) {
	if req.Op == addonapi.OpPanelAct {
		return s.panelAct(a, req)
	}
	return s.panelKept(a, req)
}

// takeKeeps reads panel.take's arguments and keeps what they claim. A take of a panel the add-on does not
// have starts over; taking it again changes the claim and leaves an ask still unanswered as it is.
func (s *Server) takeKeeps(a *addon, req addonapi.Request) error {
	var want addonapi.PanelTake
	if err := args(req, &want); err != nil {
		return err
	}
	for _, k := range want.Keeps {
		if !a.grant.Has(addonapi.CapPanelKeep) || !slices.Contains(a.grant.Keeps, k) {
			return addonapi.Errorf(addonapi.CodeDenied, `addon.json's "keeps" does not list %q`, k)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !a.panel.active {
		a.keep = panelKeepState{seq: a.keep.seq}
	}
	a.keep.claim = slices.Clone(want.Keeps)
	a.panel.want = want.Resume
	return nil
}

// PanelClaims is what id, the add-on chosen as the home screen, last said it shows itself.
func (s *Server) PanelClaims(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[id]
	if a == nil || id != s.homeChosen {
		return nil
	}
	return slices.Clone(a.keep.claim)
}

// panelKeepLoading is how long a view that just got the panel has for its first answer to the night alone: the add-on
// may be starting a browser whose page is still loading, and nobody waits on the night.
const panelKeepLoading = 20 * time.Second

func onlyNight(show []addonapi.KeptItem) bool {
	return len(show) == 1 && show[0].What == addonapi.KeepNight
}

// panelWakeWithin is how long a page that stood still has to answer once the screen is lit, or the panel
// is its again.
const panelWakeWithin = 5 * time.Second

// patient is whether show can wait for a page that is not there yet: a voice turn, which is heard either
// way, and the night. A ring, a notice and the doorbell cannot.
func patient(show []addonapi.KeptItem) bool {
	return len(show) > 0 && !slices.ContainsFunc(show, func(it addonapi.KeptItem) bool {
		return it.What != addonapi.KeepVoice && it.What != addonapi.KeepNight
	})
}

// keepLoadingLocked is whether a's page has reason not to have answered for show yet: it is still loading,
// or stood still until just now (paneldark.go).
func (s *Server) keepLoadingLocked(a *addon, show []addonapi.KeptItem, now time.Time) bool {
	switch {
	case !patient(show):
		return false
	case a.panel.says:
		woke := a.home.since
		if a.panel.lit.After(woke) {
			woke = a.panel.lit
		}
		return !a.panel.drawn && now.Sub(woke) < panelWakeWithin
	case a.keep.ok != 0:
		return false
	case onlyNight(show):
		return now.Sub(a.home.since) < panelKeepLoading
	}
	return s.homeAwaitedLocked(a, now)
}

// PanelKeeps is whether id, the add-on chosen as the home screen, can be asked to show something in the
// device's place at all (panel.keep), whatever it claimed.
func (s *Server) PanelKeeps(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[id]
	return a != nil && id == s.homeChosen && a.grant.Has(addonapi.CapPanelKeep)
}

// PanelKeep tells the home view what it is to show in the device's place (nothing for an empty show), and
// says whether it keeps the screen over that: false for nothing, for an add-on that does not have the
// panel as the home screen, and for one that has not answered in time, which counts as a failure of the
// view as an offer not answered does. The night and a voice turn asked of a view that is still loading have
// longer (keepLoadingLocked), and are asked again meanwhile, since a page that was not there yet has not
// heard it. Something else coming up in that time is the device's to draw if unanswered, and no failure of
// the view.
func (s *Server) PanelKeep(id string, show []addonapi.KeptItem) bool {
	s.mu.Lock()
	a := s.addons[id]
	if a == nil || id != s.homeChosen || !a.panel.active {
		s.mu.Unlock()
		return false
	}
	k, now := &a.keep, s.Now()
	loading := s.keepLoadingLocked(a, k.show, now)
	if !k.waits.IsZero() && now.Sub(k.waits) > addonapi.PanelKeepWithin && !(loading && patient(show)) {
		// No failure of the view's where the device asked for more than it claimed, or asked first of a
		// view it had only just brought up for this (OfferPanelFor).
		excused := loading || k.ok == 0 && a.home.broughtFor ||
			slices.ContainsFunc(k.show, func(it addonapi.KeptItem) bool { return !slices.Contains(k.claim, it.What) })
		k.show, k.waits = nil, time.Time{}
		if !excused {
			s.homeFailedLocked(a, now, "it did not confirm what it was to show")
		}
		s.mu.Unlock()
		return false
	}
	every := addonapi.PanelKeepAskAgain
	if loading && !k.waits.IsZero() {
		every = addonapi.PanelKeepWithin
	}
	again := len(show) > 0 && (k.waits.IsZero() || loading) && now.Sub(k.sent) >= every
	if slices.Equal(show, k.show) && !again {
		s.mu.Unlock()
		return len(show) > 0
	}
	k.seq++
	if !slices.Equal(show, k.show) {
		k.since = k.seq
	}
	k.show, k.sent = slices.Clone(show), now
	ev := addonapi.PanelKeep{Seq: k.seq, Show: k.show}
	switch {
	case len(show) == 0:
		ev.Show, k.waits = []addonapi.KeptItem{}, time.Time{}
	default:
		ev.WithinMs = int(addonapi.PanelKeepWithin.Milliseconds())
		if k.waits.IsZero() {
			k.waits = now
		}
	}
	s.mu.Unlock()
	s.Emit(id, addonapi.EventPanelKeep, ev)
	return len(show) > 0
}

// panelKept is panel.kept: a's answer to a panel.keep.
func (s *Server) panelKept(a *addon, req addonapi.Request) (any, error) {
	var v addonapi.PanelKept
	if err := args(req, &v); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &a.keep
	switch {
	case v.Seq == k.seq:
		k.waits = time.Time{}
	case v.Seq < k.seq && !k.waits.IsZero():
		k.waits = k.sent // it answers: the newer ask has its own time
	}
	if v.Seq <= k.seq {
		k.ok = max(k.ok, v.Seq)
	}
	return nil, nil
}

// PanelActor ends what a home view shows in the device's place, for panel.act; a Device may be one. do is
// one of addonapi's Act values and shown what the view was asked to show: nothing else is touched.
type PanelActor interface {
	PanelAct(do string, shown []addonapi.KeptItem) error
}

// actsOn is what of a show each thing panel.act does needs to be in it.
var actsOn = map[string][]string{
	addonapi.ActRingStop:      {addonapi.KeepTimer, addonapi.KeepAlarm},
	addonapi.ActRingSnooze:    {addonapi.KeepAlarm},
	addonapi.ActNotifyDismiss: {addonapi.KeepNotify},
	addonapi.ActVoiceStop:     {addonapi.KeepVoice},
}

// panelAct is panel.act: only the home view that has the panel, and only for what is in the show it has
// confirmed and that is still the one up.
func (s *Server) panelAct(a *addon, req addonapi.Request) (any, error) {
	var v addonapi.PanelAct
	if err := args(req, &v); err != nil {
		return nil, err
	}
	whats, known := actsOn[v.Do]
	if !known {
		return nil, bad(`"do" is one of ring.stop, ring.snooze, notify.dismiss and voice.stop`)
	}
	actor, ok := s.Device.(PanelActor)
	if !ok {
		return nil, addonapi.Errorf(addonapi.CodeUnavailable, "this device takes no panel.act")
	}
	s.mu.Lock()
	k := &a.keep
	var err error
	switch {
	case a.grant.ID != s.homeChosen || !a.panel.active:
		err = addonapi.Errorf(addonapi.CodeDenied, "only the home view that has the panel ends what it shows")
	case v.Seq < k.since || v.Seq > k.seq:
		err = addonapi.Errorf(addonapi.CodeNotFound, "seq %d is not of what is up now", v.Seq)
	case k.ok < k.since:
		err = addonapi.Errorf(addonapi.CodeNotFound, "panel.kept has not confirmed what is up now")
	case !slices.ContainsFunc(k.show, func(it addonapi.KeptItem) bool { return slices.Contains(whats, it.What) }):
		err = addonapi.Errorf(addonapi.CodeNotFound, "%s: the view was not asked to show any of it", v.Do)
	}
	shown := slices.Clone(k.show)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return nil, actor.PanelAct(v.Do, shown)
}
