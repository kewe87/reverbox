package setup

// The language the commands without Home Assistant are said in (feature/offlinecmd) is the screen's
// language setting. A device without a screen has nowhere else to choose it, so its setup page asks
// beside the recognizer's address.

import (
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/firstrun"
	"github.com/HuskerMinion/techo5/echod/internal/feature/offlinecmd"
)

// offlineLanguageNow is the choice shown: the language set, or English where there are no words for it.
func offlineLanguageNow() string {
	lang, _, _ := strings.Cut(config.Get().Screen.Language, "-")
	if !slices.Contains(offlinecmd.Languages(), lang) {
		return "en"
	}
	return lang
}

// offlineLanguageField is the choice among the languages there are words for, each in its own words;
// nothing on a device with a screen.
func offlineLanguageField() string {
	if hasScreen {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<label for="olang">%s</label><select id="olang" name="offlinelang">`, tr("web_brain_language"))
	now := offlineLanguageNow()
	for _, code := range offlinecmd.Languages() {
		name := code
		for _, l := range firstrun.Languages {
			if l.Code == code {
				name = l.Name
			}
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, html.EscapeString(code), selected(code == now), html.EscapeString(name))
	}
	b.WriteString(`</select>`)
	return b.String()
}

// saveOfflineLanguage keeps a changed choice. The one shown is not saved, so that a language left unset,
// or one with no words, stays as it is.
func saveOfflineLanguage(r *http.Request) string {
	lang := r.PostFormValue("offlinelang")
	if hasScreen || lang == offlineLanguageNow() || !slices.Contains(offlinecmd.Languages(), lang) {
		return ""
	}
	if err := config.Set().Screen().Language(lang); err != nil {
		return err.Error()
	}
	return ""
}
