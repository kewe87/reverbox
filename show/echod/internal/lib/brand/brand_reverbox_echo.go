//go:build reverbox && !panel

package brand

// others are the programs on a phone, a computer or a tablet.
const others = `Cast|Deck|Panel`

// appNumbered is whether versions are an app's own (0.1.x) rather than this edition's calendar ones.
const appNumbered = false

// Own changes nothing here (brand_reverbox_panel.go).
func Own(s string) string { return s }
