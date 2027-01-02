//go:build panel && reverbox

package layout

import "os"

// modelName is what a panel calls itself, before the tablet's own model.
const modelName = "Reverbox Panel"

// legacyName is the name a panel set up before this edition goes by while nobody has renamed it.
const legacyName = "TECHO5 Panel"

// DefaultName is the fallback display name when a device has none recorded.
var DefaultName = panelName(StateDir)

// Maker is the maker a person reads where the program names one.
var Maker = "Reverbox"

// A product name stamped at build time stays.
func init() {
	if Product == "TECHO5" {
		Product = Maker
	}
}

// panelName is the name a panel with none recorded goes by, from what its directory dir holds. An
// unnamed device's name is also what Home Assistant knows its actions by (NodeName), so one set up
// before this edition keeps the name it had: it has an address (mac_panel.go) and no mark. A new one is
// marked, before it has an address, and goes by the edition's name from then on.
func panelName(dir string) string {
	mark := dir + "/reverbox-name"
	if _, err := os.Stat(mark); err == nil {
		return modelName
	}
	if _, err := os.Stat(dir + "/mac"); err == nil {
		return legacyName
	}
	// Where the mark cannot be written, the address cannot be either: the next start finds neither.
	if err := os.MkdirAll(dir, 0o700); err == nil {
		_ = os.WriteFile(mark, nil, 0o600)
	}
	return modelName
}
