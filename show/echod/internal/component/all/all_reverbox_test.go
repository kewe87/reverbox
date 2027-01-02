//go:build reverbox

package all

import "slices"

// What the Reverbox edition changes of what is registered (component/profile_reverbox.go).
func init() {
	// Settings sharing is not carried, so neither is its switch nor its action.
	actions = slices.DeleteFunc(actions, func(a string) bool { return a == "copy_settings" })
	notOnThisDevice = append(notOnThisDevice, "settings_sharing", "remote_api", "tessera_screen",
		"baby_monitor_listening", "baby_monitor_light", // the switch itself is security's: not listed
		"wall_clock", "wall_clock_last_sync", "wall_clock_pair", "wall_clock_status", "wall_clock_sync")
	notOnThisDevice = append(notOnThisDevice, "snapcast", "snapcast_server", "snapcast_state",
		"cast", "cast_state", "tailscale", "tailscale_status")
	notOnThisDevice = append(notOnThisDevice, reverboxEchoLeavesOut...)
	deviceSpecific = append(deviceSpecific, "show_all_settings")
}
