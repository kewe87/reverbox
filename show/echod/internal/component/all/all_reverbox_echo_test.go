//go:build reverbox && !panel

package all

// What the edition leaves out on an Echo and a panel keeps: Home view stands in the keep switch's place,
// and listening with the screen is the panel's.
var reverboxEchoLeavesOut = []string{"home_view_keeps_screen", "listen_only_with_screen_on"}
