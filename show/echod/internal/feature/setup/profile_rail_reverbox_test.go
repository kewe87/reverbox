//go:build reverbox && !dot && !spot && !panel

package setup

import (
	"html"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// railUnnamed are, in each screen language, words for what a new device keeps out of sight and the rail's
// lines would name: radio, themes, dashboards, photos, the baby monitor and reaching it from away.
var railUnnamed = map[string][]string{
	"":            {"radio", "theme", "dashboard", "photo", "baby monitor", "away from home"},
	"ca":          {"ràdio", "temes", "tauler", "fotos", "vigilabebés", "fora de casa"},
	"ca-valencia": {"ràdio", "temes", "tauler", "fotos", "vigilabebés", "fora de casa"},
	"de":          {"radio", "design", "dashboard", "foto", "babyphone", "unterwegs"},
	"es":          {"radio", "temas", "panel", "fotos", "bebés", "fuera de casa"},
	"fr":          {"radio", "thème", "tableau de bord", "photo", "babyphone", "hors du domicile"},
	"gl":          {"radio", "temas", "panel", "fotos", "vixiabebés", "fóra da casa"},
	"it":          {"radio", "temi", "dashboard", "foto", "baby monitor", "fuori casa"},
	"ja":          {"ラジオ", "テーマ", "ダッシュボード", "写真", "ベビーモニター", "外出先"},
	"nl":          {"radio", "thema", "dashboard", "foto", "babyfoon", "buitenshuis"},
	"pl":          {"radio", "motyw", "pulpit", "zdjęc", "niania", "poza domem"},
	"ro":          {"radio", "teme", "panou", "fotografi", "bebeluși", "departe de casă"},
	"tr":          {"radyo", "temalar", "dashboard", "fotoğraf", "bebek", "ev dışında"},
}

func TestProfileRail(t *testing.T) {
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	f, c := in(t)
	// A device that uses none of it.
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	rail := func() string {
		body := get(f, "/setup?tab=status", c).Body.String()
		_, after, ok := strings.Cut(body, `<nav class="rail">`)
		nav, _, end := strings.Cut(after, `</nav>`)
		if !ok || !end {
			t.Fatalf("no rail:\n%s", body)
		}
		return nav
	}
	for lang, words := range railUnnamed {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		for _, showAll := range []bool{false, true} {
			if err := component.SetShowAll(showAll); err != nil {
				t.Fatal(err)
			}
			nav := rail()
			for _, tb := range shownTabs() {
				whole := tr(tb.blurbKey)
				drawn := strings.Contains(nav, "<small>"+html.EscapeString(whole)+"</small>")
				_, lists := railItems[tb.id]
				// Privacy's line names the baby monitor and network's reaching it from away, neither of
				// which is shipped: those two are never drawn whole.
				if drawn != (showAll && tb.id != "privacy" && tb.id != "network" || !lists) {
					t.Errorf("%q show all %v: %s's whole line drawn = %v", lang, showAll, tb.id, drawn)
				}
			}
			for i, word := range words {
				never := i >= 4 // the baby monitor and reaching it from away, not shipped
				// The tabs' names are not their lines.
				var lines strings.Builder
				for _, part := range strings.Split(nav, "<small>")[1:] {
					line, _, _ := strings.Cut(part, "</small>")
					lines.WriteString(strings.ToLower(html.UnescapeString(line)) + "\n")
				}
				if got := strings.Contains(lines.String(), word); got != (showAll && !never) {
					t.Errorf("%q show all %v: %q named = %v", lang, showAll, word, got)
				}
			}
		}
	}

	// A baby monitor saved on by a build with it is not named.
	if err := component.SetShowAll(false); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Screen().Language(""); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Security().Baby(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Set().Security().Baby(false) })
	if got := tabs[7].blurb(); tabs[7].id != "privacy" || got != "Lock, remote access" {
		t.Errorf("a device with the baby monitor saved on: %q", got)
	}
}
