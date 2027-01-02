//go:build !reverbox

// Package brand is the product name and mark a build shows. A build with the reverbox tag shows
// Reverbox's; every other shows TECHO5's, as written where it is written. Names other programs or
// stored settings go by (paths, protocols, saved values) are not this package's and never change.
package brand

// Name is the product's name.
const Name = "TECHO5"

// Text is s as this build words it.
func Text(s string) string { return s }

// Own is Text for what only a panel rewords: its edition's other devices show it as written.
func Own(s string) string { return s }

// Version is v as a person reads it: as it is.
func Version(v string) string { return v }

// BasedOn is format filled with what the build is made from, or "" for TECHO5's own.
func BasedOn(string) string { return "" }

// Keyed is Text for the catalog entry key.
func Keyed(_, s string) string { return s }

// PageHead is what the setup page's head carries for the mark: nothing here.
func PageHead() string { return "" }

// Notice is where the product says what it is built on, in lang: nothing here.
func Notice(string) string { return "" }
