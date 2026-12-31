package catalog

import "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

// The levels of home views, and of a panel that comes back, are added from here, so the list itself is
// left as it is.
func init() {
	Features = append(Features, addonapi.LevelPanelHome1, addonapi.LevelPanelKeep1, addonapi.LevelPanelResume1, addonapi.LevelPanelAwake1)
}
