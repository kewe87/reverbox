//go:build reverbox

package setup

import (
	"regexp"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/brand"
)

// No page of the setup page shows TECHO5, but where it says what Reverbox is built on, in the names of
// other programs, and about TECHO5's own add-on catalog. Every page carries the title and the mark.
func TestReverboxSetupPages(t *testing.T) {
	pages := allPages(t)
	allowed := []string{brand.Notice(pageLang()), tr("web_addons_intro"), tr("web_addons_own_warning"),
		// The original catalog among the add-on sources, by its own name, and what came from it.
		`<strong>TECHO5</strong> <code>github.com/HuskerMinion/techo5</code>`,
		trf("addonsrc_from_s_s", "TECHO5", "github.com/HuskerMinion/techo5")}
	otherPrograms := regexp.MustCompile(`TECHO5[ -](?:Cast|Deck|Panel)`)
	for name, page := range pages {
		if !strings.Contains(page, "<title>Reverbox setup</title>") {
			t.Errorf("%s: not the title", name)
		}
		if !strings.Contains(page, `<link rel="icon" href="data:image/svg+xml;base64,`) {
			t.Errorf("%s: no mark", name)
		}
		for _, a := range allowed {
			page = strings.ReplaceAll(page, a, "")
		}
		page = otherPrograms.ReplaceAllString(page, "")
		if i := strings.Index(page, "TECHO5"); i >= 0 {
			t.Errorf("%s says TECHO5: %q", name, page[max(0, i-120):min(len(page), i+80)])
		}
	}
	if !strings.Contains(pages["status"], brand.Notice(pageLang())) || !strings.Contains(pages["status"], ">TECHO5</a>") {
		t.Error("the Status tab does not say what Reverbox is built on")
	}
}
