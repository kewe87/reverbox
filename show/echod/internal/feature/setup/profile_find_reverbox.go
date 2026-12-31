//go:build reverbox

package setup

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/palette"
)

// Find a setting (find.go) in the Reverbox edition. The cards out of sight are already gone from a tab
// drawn to be searched; the fields hidden by style in a card that stays are taken from what is matched
// here, as are the words that would find them.

// hiddenKeywords are find's extra words for a card that stand for a group: they go with it.
var hiddenKeywords = map[string]map[string]string{
	"screen":    {"slideshow": "slideshow", "screensaver": "slideshow"},
	"streaming": {"spotify": "spotify", "cast": "cast", "dlna": "dlna"},
}

// profileKeywords are a card's keywords without those of what is out of sight.
func profileKeywords(card string, keys []string) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool {
		g := hiddenKeywords[card][k]
		return g != "" && component.ProfileHides(g)
	})
}

// profileSearched is a drawn card as a find reads it: without the fields hidden by style.
func profileSearched(card string, drawn []byte) []byte {
	var selectors []string
	for _, g := range component.ProfileHidden(config.Get()) {
		for _, css := range g.CSS {
			if sel, ok := strings.CutPrefix(css, "#sec-"+card+" "); ok {
				selectors = append(selectors, sel)
			}
		}
	}
	if len(selectors) == 0 {
		return drawn
	}
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(bytes.NewReader(drawn), body)
	if err != nil {
		return drawn
	}
	for _, n := range nodes {
		body.AppendChild(n)
	}
	var cut []*html.Node
	for n := range body.Descendants() {
		if n.Type == html.ElementNode && slices.ContainsFunc(selectors, func(s string) bool { return matches(n, s) }) {
			cut = append(cut, n)
		}
	}
	for _, n := range cut {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
	var out bytes.Buffer
	for n := range body.ChildNodes() {
		if err := html.Render(&out, n); err != nil {
			return drawn
		}
	}
	return out.Bytes()
}

// matches is whether n is what sel selects, of the kinds of selector the profile's list is written in:
// tag, #id, .class, [attr=value], :has(...), each with A+B and A~B.
func matches(n *html.Node, sel string) bool {
	depth := 0
	for i := len(sel) - 1; i > 0; i-- {
		switch c := sel[i]; {
		case c == ')':
			depth++
		case c == '(':
			depth--
		case depth == 0 && (c == '+' || c == '~'):
			if !compound(n, sel[i+1:]) {
				return false
			}
			for p := n.PrevSibling; p != nil; p = p.PrevSibling {
				if p.Type != html.ElementNode {
					continue
				}
				if matches(p, sel[:i]) {
					return true
				}
				if c == '+' {
					return false
				}
			}
			return false
		}
	}
	return compound(n, sel)
}

// compound is matches for a selector with nothing before it.
func compound(n *html.Node, sel string) bool {
	if sel == "*" {
		return true
	}
	sel, has, hasIt := strings.Cut(sel, ":has(")
	if hasIt && !hasElement(n, strings.TrimSuffix(has, ")")) {
		return false
	}
	sel, attr, attrIt := strings.Cut(sel, "[")
	if attrIt {
		key, value, _ := strings.Cut(strings.TrimSuffix(attr, "]"), "=")
		if attrOf(n, key) != value {
			return false
		}
	}
	sel, class, classIt := strings.Cut(sel, ".")
	if classIt && !slices.Contains(strings.Fields(attrOf(n, "class")), class) {
		return false
	}
	tag, id, idIt := strings.Cut(sel, "#")
	return (!idIt || attrOf(n, "id") == id) && (tag == "" || n.Data == tag)
}

// hasElement is :has: "+sel" is the element after n, anything else one inside it.
func hasElement(n *html.Node, sel string) bool {
	if next, ok := strings.CutPrefix(sel, "+"); ok {
		for p := n.NextSibling; p != nil; p = p.NextSibling {
			if p.Type == html.ElementNode {
				return compound(p, next)
			}
		}
		return false
	}
	for c := range n.Descendants() {
		if c.Type == html.ElementNode && compound(c, sel) {
			return true
		}
	}
	return false
}

func attrOf(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// profileLine is line, or the wording that names nothing out of sight.
func profileLine(key, line string) string {
	switch {
	case key == "ha_not_connected" && component.ProfileHides("dashboard"):
		return tr("reverbox_status_ha_not_connected")
	case key == "addons_talk_note":
		return tr("reverbox_addons_talk_note")
	}
	return line
}

// skinColors are a skin's own colors for the page: the Jarvis look's are on the page as they are on
// the screen.
func skinColors(skin string) (palette.Preset, bool) { return jarvisColors, skin == "jarvis" }

// profileStyle hides the fields out of sight in the cards drawn above it.
func profileStyle() string {
	var css []string
	for _, g := range component.ProfileHidden(config.Get()) {
		css = append(css, g.CSS...)
	}
	if len(css) == 0 {
		return ""
	}
	return "<style>" + strings.Join(css, "{display:none!important}") + "{display:none!important}</style>"
}
