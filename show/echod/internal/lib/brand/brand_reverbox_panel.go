//go:build reverbox && panel

package brand

// others are the programs on a phone or a computer. The panel's app is this product itself.
const others = `Cast|Deck`

// appNumbered: a panel's versions are its app's own, 0.1.<versionCode>, all of them this edition's.
const appNumbered = true

// Own is s as the panel's edition says it, for a text the other devices show as it is written.
func Own(s string) string { return Text(s) }
