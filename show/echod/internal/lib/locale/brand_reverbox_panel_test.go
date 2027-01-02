//go:build reverbox && panel

package locale

import "regexp"

// otherPrograms are names of programs on a phone or a computer, which keep their own. The panel's app
// is this product: no line says TECHO5 Panel.
var otherPrograms = regexp.MustCompile(`TECHO5[ -](?:Cast|Deck)`)
