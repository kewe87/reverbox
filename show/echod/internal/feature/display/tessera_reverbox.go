//go:build !dot && !spot && reverbox

package display

import (
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The Tessera page (tessera*.go in the original) is not in the Reverbox edition: the Dashboard setting
// does not offer it (dashboard.Modes), so what follows is never reached and only satisfies the display's
// shared code.

// sheetSource is where a sheet reads what its entity is doing and sends what is set: here the drawn
// dashboard alone.
type sheetSource interface {
	ClimateNow(entity string) (dashboard.ClimateNow, bool)
	FanNow(entity string) (dashboard.FanNow, bool)
	LightColor(entity string) (dashboard.LightColor, bool)
	MediaNow(entity string) (dashboard.MediaNow, bool)
	Tap(a dashboard.Action)
	SetClimate(entity string, low, high float64)
	SetHVACMode(entity, mode string)
	SetPresetMode(entity, preset string)
	AlarmNow(entity string) (dashboard.AlarmNow, bool)
	Alarm(entity, service, code string)
	VacuumState(entity string) (string, map[string]any, bool)
}

func sheets() sheetSource { return dashboard.Get() }

type tessSheets struct{}

func (tessSheets) AlarmNow(string) (dashboard.AlarmNow, bool) { return dashboard.AlarmNow{}, false }

// What the camera and cover tiles keep, for the display to hand its wake to.
var (
	tessCams = &struct {
		mu   sync.Mutex
		wake func()
	}{}
	tessCovers = &struct {
		mu   sync.Mutex
		wake func()
	}{}
)

func (d *Display) tessScene(*scene)      {}
func (d *Display) tessSheetViews(*scene) {}
func (d *Display) tessSheet(string) bool { return false }
func (d *Display) tessTap(int, int)      {}
func (d *Display) tessHold(int, int)     {}
func (d *Display) tessMove(int, int)     {}
func (d *Display) tessRelease(int, int)  {}

func (r *renderer) tesseraPage(tessera.View, bool, int, dashAdjusting, time.Time) {}
