package addonhost

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Each reason there is no token is told in words that say what to do, and never in the error's own.
func TestHASignInReasons(t *testing.T) {
	old := lendHA
	defer func() { lendHA = old }()
	for err, want := range map[error]string{
		hass.ErrLongLived:          "long-lived",
		hass.ErrNoAccess:           "not signed in",
		hass.ErrSignedOut:          "no longer takes",
		hass.ErrRefused:            "no longer takes",
		hass.ErrResting:            "ask again in a minute",
		errors.New("own words, x"): "ask again in a minute",
	} {
		lendHA = func(context.Context) (string, string, time.Time, error) { return "", "", time.Time{}, err }
		_, got := haSignIn(context.Background())
		if addonapi.CodeOf(got) != addonapi.CodeUnavailable || !strings.Contains(got.Error(), want) || strings.Contains(got.Error(), "own words") {
			t.Errorf("%v: %v", err, got)
		}
	}
}
