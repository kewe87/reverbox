//go:build panel

package display

import (
	"testing"
	"time"
)

func TestATouchOnTheAppsPageCounts(t *testing.T) {
	d := &Display{}
	now := time.Now()
	awayDark.mu.Lock()
	was := awayDark.litAt
	awayDark.litAt = now.Add(-time.Hour)
	awayDark.mu.Unlock()
	t.Cleanup(func() {
		awayDark.mu.Lock()
		awayDark.litAt = was
		awayDark.mu.Unlock()
	})

	d.touchedElsewhere(now)

	if !d.touchedAt.Equal(now) {
		t.Error("Dim after idle would count on from the last finger on echod's own picture")
	}
	awayDark.mu.Lock()
	defer awayDark.mu.Unlock()
	if !awayDark.litAt.Equal(now) {
		t.Error("an empty room would put the screen out under a finger")
	}
}
