package addonhost

import "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

// Alarms is the alarms and timers now, as alarms.list gives them, for the screen's own callers.
func Alarms() addonapi.Alarms { return (&device{}).Alarms() }
