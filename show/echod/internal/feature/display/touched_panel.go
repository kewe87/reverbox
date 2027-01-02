//go:build panel

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/panelctl"
)

// A panel's app can show a page of its own over the picture, and fingers on that never reach the
// touch line. It says "touched" for them.
func init() {
	panelctl.Handle("touched", func([]string) { Get().touchedElsewhere(time.Now()) })
}

// touchedElsewhere counts a finger this daemon did not see as use of the screen: Dim after idle and
// Screen off when nobody is near wait anew.
func (d *Display) touchedElsewhere(now time.Time) {
	d.mu.Lock()
	d.touchedAt = now
	d.mu.Unlock()
	awayDark.mu.Lock()
	awayDark.litAt = now
	awayDark.mu.Unlock()
	d.wake()
}
