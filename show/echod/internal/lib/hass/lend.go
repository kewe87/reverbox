package hass

import (
	"context"
	"errors"
	"time"
)

// Lending the access to an add-on that is a Home Assistant client itself (ha.signin, feature/addonhost).
// Only a sign-in's access token is lent: it runs out within half an hour, and the owner takes it back
// with the sign-in, in the Home Assistant profile or on the setup page. The refresh token stays here, and
// a long-lived token, which nothing here could take back from an add-on, is never lent.

// Why there is nothing to lend.
var (
	ErrNoAccess  = errors.New("hass: no access configured")
	ErrLongLived = errors.New("hass: the access is a long-lived token, which is not lent")
	ErrRefused   = errors.New("hass: Home Assistant refused this device's access")
	ErrResting   = errors.New("hass: Home Assistant could not be asked for a token; not asking again yet")
)

// lendRest is how long nothing is lent, and so nothing asked of Home Assistant for it, after a renewal
// that failed or an answer that this address is not let in (403, what Home Assistant's ban on an address
// with too many failed logins answers everything with).
const lendRest = time.Minute

// Lend is Home Assistant's address, the sign-in's access token, renewed first if it is about to run out,
// and when it does.
func (c *Client) Lend(ctx context.Context) (url, token string, expires time.Time, err error) {
	if err := c.lendable(); err != nil {
		return "", "", time.Time{}, err
	}
	acc, err := c.token(ctx, false)
	if err != nil {
		if !errors.Is(err, ErrSignedOut) {
			err = ErrResting
		}
		return "", "", time.Time{}, err
	}
	// Replaced or refused while it was renewed: judged as it is now.
	if err := c.lendable(); err != nil {
		return "", "", time.Time{}, err
	}
	if acc.Refresh == "" || acc.Token == "" || time.Until(acc.Expires) <= 0 {
		return "", "", time.Time{}, ErrResting
	}
	return acc.URL, acc.Token, acc.Expires, nil
}

// lendable is why the access as it is now is not lent, or nil.
func (c *Client) lendable() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.signedOut:
		return ErrSignedOut
	case c.closed || c.acc.URL == "" || c.acc.Token == "":
		return ErrNoAccess
	case c.acc.Refresh == "":
		return ErrLongLived
	case c.refused && c.refusedToken == c.acc.Token && time.Now().Before(c.acc.Expires):
		// Once that token has run out, one renewal says whether the sign-in still works.
		return ErrRefused
	case time.Now().Before(c.restUntil):
		return ErrResting
	}
	return nil
}

// rest has nothing lent for lendRest.
func (c *Client) rest() {
	c.mu.Lock()
	c.restUntil = time.Now().Add(lendRest)
	c.mu.Unlock()
}
