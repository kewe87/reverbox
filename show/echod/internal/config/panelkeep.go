package config

// Screen.HomeView's values: the device draws everything, or an add-on's browser view does.
const (
	HomeViewStandard = "standard"
	HomeViewBrowser  = "browser"
)

// HomeView saves who shows the home screen (feature/display, homeview_reverbox.go).
func (w ScreenWriter) HomeView(v string) error {
	return w.st.Update(func(c *Config) { c.Screen.HomeView = v })
}

// HomeViewKeeps is whether an add-on chosen as the home screen may keep the screen over what it shows
// itself (feature/display, addon_panelkeep.go).
func (w ScreenWriter) HomeViewKeeps(v bool) error {
	return w.st.Update(func(c *Config) { c.Screen.HomeViewKeeps = v })
}
