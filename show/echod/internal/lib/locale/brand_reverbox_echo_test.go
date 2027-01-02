//go:build reverbox && !panel

package locale

import "regexp"

// otherPrograms are names of programs on a phone, a computer or a tablet, which keep their own.
var otherPrograms = regexp.MustCompile(`TECHO5[ -](?:Cast|Deck|Panel)`)
