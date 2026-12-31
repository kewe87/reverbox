//go:build !dot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/timer"
)

// A timer of Home Assistant's that it has said nothing of since it went away has Stop even where Home
// Assistant cannot be asked to cancel it; one it still holds does not.
func TestAnAwayTimerHasStop(t *testing.T) {
	was := haStoppable
	haStoppable = func() bool { return false }
	t.Cleanup(func() { haStoppable = was })

	rows := timerRows(sheetView{timers: []timer.Countdown{
		{ID: "away", Left: time.Minute, Active: true, Away: true},
		{ID: "theirs", Left: time.Minute, Active: true},
	}})
	if rows[0].kind != ctlButton {
		t.Errorf("the away timer's row has no Stop: %+v", rows[0])
	}
	if rows[1].kind == ctlButton {
		t.Errorf("Home Assistant's timer has a Stop it cannot act on: %+v", rows[1])
	}
}
