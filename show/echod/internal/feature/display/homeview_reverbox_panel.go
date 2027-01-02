//go:build reverbox && panel && !dot

package display

// A panel's home view is the app's page (homeview_panel.go), with Home view keeps the screen and Clock
// style as on every panel (addon_panelkeep_switch.go): there is no choice of Home view to offer.
func homeViewRows() []settingRow { return nil }

func homeViewTap() {}
