//go:build reverbox && !dot && !panel

package all

// Home view (display/homeview_reverbox.go) stands in the keep switch's place, on an Echo with a screen.
func init() { deviceSpecific = append(deviceSpecific, "home_view") }
