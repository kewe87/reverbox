//go:build !reverbox

package locale

import "testing"

// Without the reverbox tag every line is the catalog's own, byte for byte.
func TestTextAsTheCatalogSaysIt(t *testing.T) {
	for key, english := range uiEnglish {
		if got := Text("en", key); got != english {
			t.Errorf("%s: %q, the catalog says %q", key, got, english)
		}
		for lang, lines := range uiTranslations {
			if want := lines[key]; want != "" && Text(lang, key) != want {
				t.Errorf("%s %s: %q, the catalog says %q", lang, key, Text(lang, key), want)
			}
		}
	}
	if got := Text("en", "web_page_title"); got != "TECHO5 setup" {
		t.Errorf("setup title %q", got)
	}
}
