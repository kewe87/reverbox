//go:build reverbox

package all

import "slices"

// What the Reverbox edition changes of what is registered (all_reverbox.go).
func init() {
	// Settings sharing is not carried, so neither is its switch nor its action.
	actions = slices.DeleteFunc(actions, func(a string) bool { return a == "copy_settings" })
	notOnThisDevice = append(notOnThisDevice, "settings_sharing", "remote_api", "tessera_screen",
		"baby_monitor", "baby_monitor_listening", "baby_monitor_light",
		"wall_clock", "wall_clock_last_sync", "wall_clock_pair", "wall_clock_status", "wall_clock_sync",
		"snapcast", "snapcast_server", "snapcast_state", "cast", "cast_state",
		"tailscale", "tailscale_status")
	// The Spotify receiver, the Echo Dot 4th gen's clock readout and the Dot 5th gen's ultrasound
	// presence are not carried either.
	gone := append([]string{"spotify_connect", "presence", "presence_detection", "presence_sensitivity"},
		clockDisplay...)
	deviceSpecific = slices.DeleteFunc(deviceSpecific, func(id string) bool { return slices.Contains(gone, id) })
}
