//go:build reverbox && panel

package config

// panelDefaults is what a new panel starts with besides: the app's page shows what comes up itself, as
// the browser view does on an Echo Show, and the screen here is drawn where it does not answer. A
// tablet listens only while its screen is on.
func panelDefaults(c *Config) {
	c.Screen.HomeViewKeeps = true
	c.Microphone.OnlyScreenOn = true
	c.Profile.EditionAdopted = true
}

// adoptEdition gives a panel set up before this edition the edition's look and has it listen only
// while its screen is on, once: the app is installed over the one before, with its settings. A look or
// turn screen its owner chose stays, and so does whatever is chosen from then on. A stored "off" for
// listening is not told apart from never set, so it is turned on that once.
func (c *Config) adoptEdition() {
	if c.Profile.EditionAdopted {
		return
	}
	c.Profile.EditionAdopted = true
	c.Microphone.OnlyScreenOn = true
	if c.Screen.Skin == "" {
		c.Screen.Skin = "jarvis"
	}
	if c.Screen.TurnStyle == "" {
		c.Screen.TurnStyle = "jarvis"
	}
}
