//go:build reverbox

// Package brand is the product name and mark a build shows. A build with the reverbox tag shows
// Reverbox's; every other shows TECHO5's, as written where it is written. Names other programs or
// stored settings go by (paths, protocols, saved values) are not this package's and never change.
package brand

import (
	_ "embed"
	"encoding/base64"
	"html"
	"regexp"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// Name is the product's name.
const Name = "Reverbox"

// upstream is the name the text is written with.
const upstream = "TECHO5"

// product finds the product's name, and with it the word that makes it the name of another program,
// which keeps its own (others: brand_reverbox_echo.go, brand_reverbox_panel.go).
var product = regexp.MustCompile(upstream + `([ -](?:` + others + `))?`)

// catalogKeys are the lines about the add-on catalog, which is TECHO5's own, kept and looked over by
// its maintainers: they keep saying so. So does the line naming the version an add-on needs: those are
// TECHO5's version numbers, the edition having none of its own yet.
var catalogKeys = map[string]bool{
	"web_addons_intro":       true,
	"web_addons_withdrawn_s": true,
	"web_addons_own_warning": true,
	"web_addons_needs_s":     true,
}

// Text is s with the product named as this build is.
func Text(s string) string {
	if !strings.Contains(s, upstream) {
		return s
	}
	return product.ReplaceAllStringFunc(s, func(found string) string {
		if found != upstream {
			return found
		}
		return Name
	})
}

// Keyed is Text for the catalog entry key.
func Keyed(key, s string) string {
	if catalogKeys[key] {
		return s
	}
	return Text(s)
}

//go:embed reverbox-mark.svg
var markSVG []byte

// PageHead is the setup page's tab icon, and the mark before its heading.
func PageHead() string {
	uri := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(markSVG)
	return `<link rel="icon" href="` + uri + `">
<style>.wrap h1::before{content:"";display:inline-block;width:1.4em;height:1.4em;margin-right:.45em;vertical-align:-.35em;background:url(` + uri + `) center/contain no-repeat}</style>
`
}

// Notice says what the product is built on, in lang, English where it has no words of its own. It
// names TECHO5 on purpose, so it is never put through Text.
func Notice(lang string) string {
	link := `<a href="https://github.com/HuskerMinion/techo5">TECHO5</a>`
	if v := strings.TrimPrefix(layout.TECHO5Base, "v"); v != "" {
		link += " " + html.EscapeString(v)
	}
	if lang == "de" {
		return Name + " baut auf " + link + " auf."
	}
	return Name + " is based on " + link + "."
}
