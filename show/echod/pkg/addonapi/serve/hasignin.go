package serve

import (
	"context"
	"errors"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// haSignInOp answers ha.signin. What it answers is a secret: nothing here logs it, and an error other
// than an *addonapi.Error is told and logged as no more than that it failed.
func (s *Server) haSignInOp(c *conn, req addonapi.Request) (any, error) {
	if err := args(req, &addonapi.None{}); err != nil {
		return nil, err
	}
	a := c.a
	if s.HASignIn == nil {
		return nil, addonapi.Errorf(addonapi.CodeUnavailable, "this device gives add-ons no Home Assistant sign-in")
	}
	s.mu.Lock()
	ok := a.signIns.take(s.Now())
	s.mu.Unlock()
	if !ok {
		s.strike(a)
		return nil, addonapi.Errorf(addonapi.CodeRateLimited, "%s %d at once, then one every %v", req.Op, addonapi.HASignInBurst, addonapi.HASignInEvery)
	}
	ctx, cancel := context.WithTimeout(a.ctx, addonapi.HASignInWait)
	defer cancel()
	in, err := s.HASignIn(ctx)
	if a.ctx.Err() != nil {
		return nil, addonapi.Errorf(addonapi.CodeUnavailable, "the add-on is being stopped")
	}
	if err != nil {
		var e *addonapi.Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, addonapi.Errorf(addonapi.CodeUnavailable, "the device could not get a Home Assistant token")
	}
	if in.URL == "" || in.AccessToken == "" || in.ExpiresIn <= 0 {
		return nil, addonapi.Errorf(addonapi.CodeUnavailable, "the device has no Home Assistant token to give")
	}
	in.ExpiresIn = min(in.ExpiresIn, int(addonapi.HASignInMost.Seconds()))
	return in, nil
}
