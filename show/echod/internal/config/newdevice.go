package config

// loadDevice is Load for the device's own settings file: with none there, the device is new. Load
// itself, and so Use in tests, leaves a missing file at Defaults.
func loadDevice(path string) (*Store, error) {
	st, err := Load(path)
	switch {
	case st.missing:
		st.c.newDevice()
	case err == nil:
		st.c.adoptEdition()
	}
	return st, err
}

// newDevice sets what a device nobody has used yet starts with, where that differs from Defaults: it
// runs only for a device with no settings file (loadDevice) and after a reset for someone else
// (FirstRunWriter.ForSomeoneElse).
//
// Not in Defaults, which every file is read over: a key a file does not mention keeps the default, so
// a new value there would change devices already set up. A setting saved empty ("None") is left out
// of the file too, and would come back as the new value at the next start.
func (c *Config) newDevice() {
	// The Jarvis look: the display's built-in skin and turn screen, both by this id.
	c.Screen.Skin = "jarvis"
	c.Screen.TurnStyle = "jarvis"
	// What an edition built with a profile starts with besides.
	ProfileDefaults(c)
}
