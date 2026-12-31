package serve

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A home view keeping the screen awake (panelawake1, addonapi/panelawake.go). When it last asked is with
// the panel it has (panelState.awake), so it goes with the panel: another add-on, a screen of the
// device's own, or the add-on ending.

func init() {
	needs[addonapi.OpPanelAwake] = addonapi.CapPanelAwake
}

// awakeOp is panel.awake.
func (s *Server) awakeOp(a *addon, req addonapi.Request) (any, error) {
	var v addonapi.PanelAwake
	if err := args(req, &v); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !v.On:
		a.panel.awake = time.Time{}
	case a.grant.ID != s.homeChosen || !a.panel.active:
		return nil, addonapi.Errorf(addonapi.CodeDenied, "only the home view that has the panel keeps the screen awake")
	default:
		a.panel.awake = s.Now()
	}
	return nil, nil
}

// PanelAwake is whether the home view, with the panel, has asked within PanelAwakeFor to have the screen
// kept awake.
func (s *Server) PanelAwake() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.addons[s.homeChosen]
	return a != nil && a.panel.active && !a.panel.awake.IsZero() && s.Now().Sub(a.panel.awake) < addonapi.PanelAwakeFor
}
