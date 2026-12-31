//go:build reverbox

package locale

import (
	"regexp"
	"strings"
	"testing"
)

// otherPrograms are names of programs on a phone, a computer or a tablet, which keep their own.
var otherPrograms = regexp.MustCompile(`TECHO5[ -](?:Cast|Deck|Panel)`)

// No line of any language shows TECHO5, but for other programs' names and the lines about TECHO5's own
// add-on catalog.
func TestReverboxInEveryLanguage(t *testing.T) {
	catalog := map[string]bool{"web_addons_intro": true, "web_addons_withdrawn_s": true, "web_addons_own_warning": true, "web_addons_needs_s": true}
	langs := []string{"en"}
	for lang := range uiTranslations {
		langs = append(langs, lang)
	}
	named := 0
	for _, lang := range langs {
		for key := range uiEnglish {
			said := Text(lang, key)
			if strings.Contains(said, "Reverbox") {
				named++
			}
			if catalog[key] {
				continue
			}
			if strings.Contains(otherPrograms.ReplaceAllString(said, ""), "TECHO5") {
				t.Errorf("%s %s still says TECHO5: %s", lang, key, said)
			}
		}
		for key := range updateEnglish {
			if said := UpdateText(lang, key); strings.Contains(said, "TECHO5") {
				t.Errorf("%s update %s still says TECHO5: %s", lang, key, said)
			}
		}
	}
	if named == 0 {
		t.Fatal("no line names Reverbox")
	}
	if got := Text("en", "web_page_title"); got != "Reverbox setup" {
		t.Errorf("setup title %q", got)
	}
	if got := Text("en", "cast_scan_it_in_the_app"); !strings.Contains(got, "TECHO5 Cast") {
		t.Errorf("the phone app lost its name: %q", got)
	}
	if got := Text("en", "web_addons_intro"); !strings.Contains(got, "TECHO5's catalog") {
		t.Errorf("the catalog lost whose it is: %q", got)
	}
}
