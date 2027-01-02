//go:build panel && !reverbox

package layout

// modelName is what a panel calls itself, before the tablet's own model.
const modelName = "TECHO5 Panel"

// DefaultName is the fallback display name when a device has none recorded.
var DefaultName = "TECHO5 Panel"

// Maker is the maker a person reads where the program names one.
var Maker = Manufacturer
