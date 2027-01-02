//go:build reverbox && !dot && !panel

package display

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// asksAllOfTheView is whether the view is asked for what it did not claim.
const asksAllOfTheView = true

// unchooseHomeView chooses something other than the home view.
func unchooseHomeView(t *testing.T, _ *Display) {
	t.Helper()
	if err := config.Set().Screen().HomeView(config.HomeViewStandard); err != nil {
		t.Fatal(err)
	}
}
