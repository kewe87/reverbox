//go:build reverbox

// Package snapcast is not in the Reverbox edition: no client is started and nothing plays through it.
// The settings a build with it saved are left as they are.
package snapcast

// Client is the Snapcast client that is not there.
type Client struct{}

var none Client

// Get is that client.
func Get() *Client { return &none }

// Playing is whether it plays: it does not.
func (c *Client) Playing() bool { return false }
