package addonhost

import (
	"context"
	"errors"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// lendHA is the device's own Home Assistant access as far as it may be handed on (hass.Lend).
var lendHA = func(ctx context.Context) (url, token string, expires time.Time, err error) {
	return hass.Get().Lend(ctx)
}

// haSignIn answers ha.signin for an add-on the owner agreed to that for: the one place where one gets a
// Home Assistant token (ha.go gives values and answers). Its errors are these words and no others, since
// they reach the add-on and may end up in its log.
func haSignIn(ctx context.Context) (addonapi.HASignIn, error) {
	url, token, expires, err := lendHA(ctx)
	switch {
	case err == nil:
		return addonapi.HASignIn{URL: url, AccessToken: token, ExpiresIn: int(time.Until(expires).Seconds())}, nil
	case errors.Is(err, hass.ErrLongLived):
		return addonapi.HASignIn{}, addonapi.Errorf(addonapi.CodeUnavailable,
			"this device was given a long-lived Home Assistant token, which is not passed on; signing in with Connect to Home Assistant on its setup page replaces it")
	case errors.Is(err, hass.ErrNoAccess):
		return addonapi.HASignIn{}, addonapi.Errorf(addonapi.CodeUnavailable,
			"this device is not signed in to Home Assistant; Connect to Home Assistant on its setup page does that")
	case errors.Is(err, hass.ErrSignedOut), errors.Is(err, hass.ErrRefused):
		return addonapi.HASignIn{}, addonapi.Errorf(addonapi.CodeUnavailable,
			"Home Assistant no longer takes this device's sign-in; Connect to Home Assistant on its setup page signs it in again")
	}
	return addonapi.HASignIn{}, addonapi.Errorf(addonapi.CodeUnavailable, "Home Assistant gives this device no token at the moment; ask again in a minute")
}
