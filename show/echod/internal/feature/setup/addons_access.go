package setup

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
)

// What an add-on's card says of its last seven days: what it used and what it was refused
// (feature/addons, access.go).

// addonAccess is a variable, for the tests.
var addonAccess = func(f *addons.Feature, id string) []addons.Access { return f.History(id) }

// refusedCount is how often an add-on was refused something.
func refusedCount(list []addons.Access) (n uint64) {
	for _, a := range list {
		if a.Denied {
			n += a.Count
		}
	}
	return n
}

// addonHistory is the last seven days of an installed add-on: folded shut unless something was refused.
// uncounted says the refused connections could not be counted, so an empty list is not said to be one
// with nothing to say.
func addonHistory(w http.ResponseWriter, list []addons.Access, uncounted bool) {
	open := ""
	if refusedCount(list) > 0 || uncounted {
		open = " open"
	}
	fmt.Fprintf(w, `<details%s><summary class="note">%s</summary><p class="note">%s</p>`, open,
		html.EscapeString(tr("web_addons_history_title")), html.EscapeString(tr("web_addons_history_note")))
	if uncounted {
		fmt.Fprintf(w, `<p class="note bad">%s</p>`, html.EscapeString(tr("web_addons_history_uncounted")))
	}
	if len(list) == 0 {
		if !uncounted {
			fmt.Fprintf(w, `<p class="note">%s</p>`, html.EscapeString(tr("web_addons_history_none")))
		}
		fmt.Fprint(w, `</details>`)
		return
	}
	fmt.Fprint(w, `<ul class="note" style="margin:0 .9rem .9rem;padding-left:1.2rem;overflow-wrap:anywhere">`)
	for _, a := range list {
		word, cls := tr("web_addons_history_used"), ""
		if a.Denied {
			word, cls = tr("web_addons_history_refused"), ` class="bad"`
		}
		parts := []string{addons.RightWords(pageLang(), a.Right)}
		switch {
		case a.Target != "":
			parts = append(parts, a.Target)
		case a.Others:
			parts = append(parts, tr("web_addons_history_more"))
		}
		when := addons.TimesWords(pageLang(), a.Count)
		if !a.Last.IsZero() {
			when += ", " + fmt.Sprintf(tr("web_addons_history_last_s"), a.Last.Local().Format("2006-01-02 15:04"))
		}
		// Each group stays together, its separator with it, so no line starts with one.
		var row strings.Builder
		for _, p := range parts {
			fmt.Fprintf(&row, ` <span style="display:inline-block">%s&nbsp;·</span>`, html.EscapeString(p))
		}
		fmt.Fprintf(w, `<li%s><strong>%s</strong>%s <span style="display:inline-block">%s</span></li>`,
			cls, html.EscapeString(word), row.String(), html.EscapeString(when))
	}
	fmt.Fprint(w, `</ul></details>`)
}
