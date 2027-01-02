package addonhost

import "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

// PanelAct ends something as panel.act does, for the screen's own callers: shown is what was asked to
// be shown, and nothing else is ended.
func PanelAct(do string, shown []addonapi.KeptItem) error { return (&device{}).PanelAct(do, shown) }
