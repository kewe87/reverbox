//go:build !spot

package config

// nightsNever is the night hours that are no night at all.
const nightsNever = ""

// rescaleNightLight does nothing off the Spot: only the Spot's night clock changed scale.
func (c *Config) rescaleNightLight() {}
