//go:build reverbox && !panel

package config

func panelDefaults(*Config) {}

// adoptEdition changes nothing on a device with slots: it keeps the look it has.
func (c *Config) adoptEdition() {}
