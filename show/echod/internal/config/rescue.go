package config

// Rescue is what the device does about its rescue system (feature/rescuewatch), where it has one.
type Rescue struct {
	// Stays keeps a device that has lost its Wi-Fi where it is. The default, false, restarts it into the
	// rescue system after a while.
	Stays bool `json:"stays,omitempty"`
}

type RescueWriter struct{ st *Store }

func (w RescueWriter) Stays(v bool) error {
	return w.st.Update(func(c *Config) { c.Rescue.Stays = v })
}
