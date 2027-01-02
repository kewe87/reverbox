//go:build reverbox

package config

// defaultDeafInReplies: the Reverbox edition does not listen for the wake word while it speaks.
const defaultDeafInReplies = true

// ProfileDefaults is what a new device of the Reverbox edition starts with where it differs from
// Defaults. It is for a device nobody has set anything on: a missing settings file, and one reset for
// someone else. A device that already has settings keeps them.
func ProfileDefaults(c *Config) {
	// The dashboard in the browser is the home screen and shows the weather itself.
	c.Home.Weather = WeatherOff
	// It shows what comes up on the screen too.
	c.Screen.HomeView = HomeViewBrowser
	// What a panel starts with besides (profile_reverbox_panel.go).
	panelDefaults(c)
}
