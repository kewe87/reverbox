//go:build (!reverbox || panel) && !dot

package display

import (
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The home view as it is chosen outside the Reverbox edition: a Clock style, and a switch for keeping the
// screen.

// asksAllOfTheView is whether the view is asked for what it did not claim.
const asksAllOfTheView = false

// unchooseHomeView chooses something other than the home view.
func unchooseHomeView(t *testing.T, d *Display) {
	t.Helper()
	if !d.setClockStyleNamed("Big") {
		t.Fatal("Big is not a style")
	}
}

// Clock style lists the add-on, the clock holds its place in the classic look, and swipes, auto-cycle
// and the list of faces to swipe through leave it be.
func TestPanelHomeOnClockStyle(t *testing.T) {
	d, _, _ := homeDisplay(t)
	if !slices.Contains(clockStyleOptions(), "Wall (Add-on)") {
		t.Errorf("not on offer: %v", clockStyleOptions())
	}
	if clockStyleChosen().value != "addon:wall" || clockStyle() != styleClassic {
		t.Errorf("chosen %q, drawn %q", clockStyleChosen().value, clockStyle())
	}
	for _, f := range swipeFaceOptions() {
		if f.Key == "addon:wall" {
			t.Error("among the faces to swipe through")
		}
	}
	d.stepClockStyle(+1)
	if v := config.Get().Screen.ClockStyle; v != "addon:wall" {
		t.Errorf("a swipe chose %q", v)
	}
	if err := config.Set().Screen().StyleCycle(true, 60); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 5 {
		if d.styleCycleStep(now.Add(time.Duration(i)*time.Minute), true) {
			t.Error("auto-cycle turned from it")
		}
	}
	if clockStyle() != styleClassic {
		t.Errorf("auto-cycle draws %q", clockStyle())
	}
	_ = config.Set().Screen().StyleCycle(false, 0)
	// From another style, a swipe goes by it.
	if err := config.Set().Screen().ClockStyle("addon:clock"); err != nil {
		t.Fatal(err)
	}
	d.stepClockStyle(+1)
	if v := config.Get().Screen.ClockStyle; v == "addon:wall" {
		t.Error("a swipe turned to it")
	}
}

// (c) A view that does not know the level has it as before: every occasion takes the screen at once.
func TestPanelKeepNotClaimed(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t)
			o.up(r)
			if r.frame(o.phase) {
				t.Fatal("kept without having claimed it")
			}
		})
	}
}

// With the setting off a claim changes nothing.
func TestPanelKeepOffByDefault(t *testing.T) {
	for _, o := range keepOccasions {
		t.Run(o.name, func(t *testing.T) {
			r := keepDisplay(t, addonapi.Keeps...)
			if err := config.Set().Screen().HomeViewKeeps(false); err != nil {
				t.Fatal(err)
			}
			o.up(r)
			if r.frame(o.phase) {
				t.Fatal("kept with the setting off")
			}
		})
	}
}
