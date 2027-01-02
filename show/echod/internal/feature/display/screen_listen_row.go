//go:build !dot && (!reverbox || panel)

package display

import "github.com/HuskerMinion/techo5/echod/internal/feature/listengate"

// screenListenRows is the Voice group's switch for listening only while the screen is on
// (feature/listengate).
func screenListenRows() []settingRow {
	return []settingRow{{id: "screenlisten", label: tr("listen_only_screen_on"), sub: tr("listen_only_screen_on_sub"),
		kind: ctlToggle, on: listengate.Get().On()}}
}

func screenListenTap() { listengate.Get().SetOn(!listengate.Get().On()) }
