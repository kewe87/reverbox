package addonapi

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// LevelHASignIn1 is the device's own access to Home Assistant for an add-on that shows it (ha.signin).
const LevelHASignIn1 = "hasignin1"

// CapHASignIn ("hasignin1") lets the add-on ask for a token of the device's own Home Assistant sign-in,
// for one that is a Home Assistant client itself, such as a browser with a dashboard on it. Unlike
// CapHARead and CapHACall, which give it values and answers for what it lists, it reaches everything the
// device's Home Assistant user may see and do. It is a line of its own, in bold.
const CapHASignIn = "ha.signin"

// Listed from here rather than in the list itself, so that list is left as it is.
func init() {
	Capabilities = slices.Insert(Capabilities, slices.Index(Capabilities, CapHACall)+1, CapHASignIn)
}

// OpHASignIn answers an HASignIn.
const OpHASignIn = "ha.signin"

// Limits of ha.signin.
const (
	// HASignInBurst and HASignInEvery bound it: that many at once, then one every HASignInEvery.
	HASignInBurst = 4
	HASignInEvery = time.Minute
	// HASignInWait is how long it may take, when the device has to renew its sign-in first.
	HASignInWait = 10 * time.Second
	// HASignInMost is the longest ExpiresIn: what Home Assistant gives an access token.
	HASignInMost = 30 * time.Minute
)

// HASignIn is Home Assistant's address and an access token for it, good for ExpiresIn seconds. The refresh
// token it is renewed with stays with the device: an add-on asks again before the time is up. It prints
// without the token.
type HASignIn struct {
	URL         string `json:"url"`
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

func (h HASignIn) String() string {
	return fmt.Sprintf("{%s, a token for %d s}", h.URL, h.ExpiresIn)
}

func (h HASignIn) GoString() string { return h.String() }

// LogValue is the same for slog, whose JSON would name every field.
func (h HASignIn) LogValue() slog.Value { return slog.StringValue(h.String()) }

// HASignIn asks for the device's Home Assistant address and an access token (hasignin1). It is
// unavailable, saying why, where the device has none to give.
func (c *Client) HASignIn(ctx context.Context) (HASignIn, error) {
	var h HASignIn
	err := c.Call(ctx, OpHASignIn, None{}, &h)
	return h, err
}
