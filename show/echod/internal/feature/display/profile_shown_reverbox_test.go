//go:build reverbox && !dot && !spot && !panel

package display

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// What the profile keeps out of sight on the home screen and in the drawer, and what brings it back.

func profileDevice(t *testing.T) {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
}

func TestProfileRadioTab(t *testing.T) {
	profileDevice(t)
	radio := func() bool { return slices.Contains(shownTabIDs(), drawerRadio) }
	if radio() {
		t.Error("the Radio tab is shown on a device that uses no radio")
	}
	if err := config.Set().Profile().ShowAll(true); err != nil {
		t.Fatal(err)
	}
	if !radio() {
		t.Error("show all: no Radio tab")
	}
	if err := config.Set().Profile().ShowAll(false); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Home().OwnStations([]config.Station{{Name: "One", URL: "http://radio.invalid/one"}}); err != nil {
		t.Fatal(err)
	}
	if !radio() {
		t.Error("the device has a station and no Radio tab")
	}
}

func TestProfileCalendarByTheDate(t *testing.T) {
	profileDevice(t)
	d := &Display{}
	if d.OpenCalendar() {
		t.Error("the calendar opens on a device that chose none")
	}
	if err := config.Set().Calendar().Sources([]string{"calendar.one"}); err != nil {
		t.Fatal(err)
	}
	if !calendarsShown() {
		t.Error("a chosen calendar is not shown")
	}
}

func TestProfileCallButtonInUse(t *testing.T) {
	profileDevice(t)
	row := func() bool {
		for _, c := range []category{catDisplay, catSound, catConnections, catSecurity, catGeneral} {
			if ids, _ := rowsOf(c); slices.Contains(ids, "callbutton") {
				return true
			}
		}
		return false
	}
	if config.Get().Screen.CallButton || row() {
		t.Error("a new device has the Call button or its row")
	}
	if err := config.Set().Screen().CallButton(true); err != nil {
		t.Fatal(err)
	}
	if !row() {
		t.Error("the Call button is on and its row is not shown, so it cannot be turned off here")
	}
}
