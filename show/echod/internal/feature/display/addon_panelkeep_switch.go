//go:build (!reverbox || panel) && !dot

package display

import (
	"log/slog"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Who has the home screen and what it shows itself, outside the Reverbox edition's Show
// (homeview_reverbox.go there) and on every panel: the add-on chosen on Clock style, which keeps the
// screen over what it claimed where the owner turns on Home view keeps the screen. It is off otherwise.

func init() { component.Register(component.Device, keepSetting(), component.Order(61)) }

// homeKeeps is the switch.
type homeKeeps struct{ on *esphome.Switch }

var keepSetting = sync.OnceValue(func() *homeKeeps {
	h := &homeKeeps{on: &esphome.Switch{Base: esphome.Base{
		ObjectID: "home_view_keeps_screen", Name: "Home view keeps the screen", Icon: "mdi:monitor-eye",
		Category: esphome.CategoryConfig,
	}}}
	h.on.OnCommand = func(on bool) {
		h.on.Set(on)
		if err := config.Set().Screen().HomeViewKeeps(on); err != nil {
			slog.Error("saving a setting failed", "setting", "home_view_keeps_screen", "err", err)
		}
		Get().wake()
	}
	return h
})

func (h *homeKeeps) Name() string { return "home view keeps the screen" }

func (h *homeKeeps) Entities() []esphome.Entity {
	if !addons.Here {
		return nil
	}
	return []esphome.Entity{h.on}
}

func (h *homeKeeps) Restore(c config.Config) { h.on.Set(c.Screen.HomeViewKeeps) }

// panelHomeChosen is the add-on chosen on Clock style to run its own display as the home screen, or "".
func panelHomeChosen() string {
	if id, ok := panelHomeOf(config.Get().Screen.ClockStyle); ok {
		return id
	}
	return ""
}

// clockStylesOffered is what Clock style offers of list: all of it.
func clockStylesOffered(list []clockStyleChoice) []clockStyleChoice { return list }

// panelClaims is what the home view id shows itself now: nothing on a dark screen, which the device
// lights itself, or with the setting off.
func (d *Display) panelClaims(id string) []string {
	h, ok := addonHost().(panelKeeper)
	d.mu.Lock()
	on := d.on
	d.mu.Unlock()
	if !ok || !on || !config.Get().Screen.HomeViewKeeps {
		return nil
	}
	return h.PanelClaims(id)
}

// homeViewState is nothing here: the screen is not lit for a home view.
type homeViewState struct{}

// The rest is the Reverbox edition's, where the home view has the dark screen's occasions too.

func homeViewRefresh()                                     {}
func (d *Display) panelKeepFrame(time.Time, string)        {}
func (d *Display) panelKeepOffer(time.Time)                {}
func (d *Display) panelKeepDue(time.Time, string) []string { return nil }
func (d *Display) panelKeepUp(string)                      {}
func (d *Display) panelKeepAnswered(bool, bool)            {}
func (d *Display) panelKeepNightReason(kept []string) []string {
	return kept
}
func (d *Display) panelKeepLit() bool { return false }

// panelHomeUntouched is whether the screen has been left alone long enough for a home view a person put
// away to be offered again.
func (d *Display) panelHomeUntouched(now time.Time) bool {
	d.mu.Lock()
	touched := d.touchedAt
	d.mu.Unlock()
	wait, ok := config.Get().Dashboard.Return()
	if !ok {
		wait = panelHomeWait
	}
	return now.Sub(touched) >= wait
}

// panelSwipeOut ends owner's panel for a swipe down from the top edge.
func (d *Display) panelSwipeOut(h screenHost, owner string) {
	if h.ReleasePanel(owner, addonapi.PanelReasonGesture) != "" {
		panelExitChime()
	}
}

// homeViewHasScreen is never so here: a question's page takes the screen from a home view as it always
// has.
func (d *Display) homeViewHasScreen() bool { return false }
