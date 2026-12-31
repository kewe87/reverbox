//go:build reverbox && !dot

package all

// Home view (display/homeview_reverbox.go) stands in the keep switch's place, on a build with a screen.
func init() { deviceSpecific = append(deviceSpecific, "home_view") }
