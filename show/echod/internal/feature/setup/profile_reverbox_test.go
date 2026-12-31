//go:build reverbox && !dot && !spot && !panel

package setup

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The setup page in the Reverbox edition.
func TestProfilePage(t *testing.T) {
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	f, c := in(t)
	page := func(tab string) string { return get(f, "/setup?tab="+tab, c).Body.String() }
	has := func(tab, section string) bool { return strings.Contains(page(tab), `id="sec-`+section+`"`) }
	gone := []struct{ tab, section string }{
		{"screen", "dashpanel"}, {"screen", "dashboard"}, {"screen", "immich"},
		{"screen", "photos"}, {"sound", "stations"}, {"system", "calendars"}, {"system", "calendar"},
	}
	// Not shipped: never drawn, show all or not.
	never := []struct{ tab, section string }{
		{"screen", "deck"}, {"privacy", "remote"}, {"privacy", "baby"}, {"system", "share"}, {"system", "devices"},
	}
	kept := []struct{ tab, section string }{
		{"screen", "video"}, {"sound", "streaming"}, {"system", "showall"}, {"privacy", "lock"},
	}
	for _, s := range gone {
		if has(s.tab, s.section) {
			t.Errorf("%s: the %s card is drawn", s.tab, s.section)
		}
		if strings.Contains(page(s.tab), "#sec-"+s.section+`"`) {
			t.Errorf("%s: the rail still lists %s", s.tab, s.section)
		}
	}
	for _, s := range kept {
		if !has(s.tab, s.section) {
			t.Errorf("%s: the %s card is not drawn", s.tab, s.section)
		}
	}
	for _, css := range []string{"#sec-streaming p:has(input[name=spotify])", "#sec-streaming p:has(input[name=dlna])"} {
		if !strings.Contains(page("sound"), css) {
			t.Errorf("sound: %s is not hidden", css)
		}
	}
	for _, tab := range []string{"screen", "sound", "network", "system", "privacy"} {
		body := page(tab)
		if strings.Contains(strings.ReplaceAll(body, "\n", ""), "</h3><h3>") {
			t.Errorf("%s: a heading with nothing under it", tab)
		}
	}

	for _, on := range []bool{true, false} {
		v := url.Values{"what": {"showall"}}
		if on {
			v.Set("showall", "yes")
		}
		if to := post(t, f, c, v); to.Query().Get("tab") != "system" || to.Query().Get("problem") != "" {
			t.Errorf("came back to %s", to)
		}
		if config.Get().Profile.ShowAll != on {
			t.Fatalf("saved %v, want %v", !on, on)
		}
		for _, s := range gone {
			if has(s.tab, s.section) != on {
				t.Errorf("show all %v: %s drawn = %v", on, s.section, !on)
			}
		}
		for _, s := range never {
			if has(s.tab, s.section) {
				t.Errorf("show all %v: %s is drawn, though not shipped", on, s.section)
			}
		}
	}
}

// Find a setting finds nothing that is out of sight: no hidden card, no hidden field of a card that
// stays, and not by a word that stands for one; and the cards it shows hide what their tab hides.
func TestProfileFind(t *testing.T) {
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	f, c := in(t)
	find := func(q string) string { return get(f, "/setup?find="+url.QueryEscape(q), c).Body.String() }
	hit := func(page, section string) bool { return strings.Contains(page, `id="sec-`+section+`"`) }

	for _, q := range []string{"slideshow", "screensaver", "font", "spotify", "dlna"} {
		page := find(q)
		for _, section := range []string{"screen", "streaming", "photos", "immich", "themes", "fonts"} {
			if hit(page, section) {
				t.Errorf("%q finds the %s card", q, section)
			}
		}
	}
	// What is in sight on the same cards is still found, with the rest hidden.
	page := find("airplay")
	if !hit(page, "streaming") || !strings.Contains(page, "#sec-streaming p:has(input[name=spotify])") {
		t.Errorf("airplay: found %v, or the card shows what its tab hides", hit(page, "streaming"))
	}

	if err := component.SetShowAll(true); err != nil {
		t.Fatal(err)
	}
	if !hit(find("dlna"), "streaming") || !hit(find("photo"), "photos") {
		t.Error("with everything shown DLNA or the photos are not found")
	}
}

// Every kind of selector the list is written in takes its field from what a find reads.
func TestProfileSelectors(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	component.ProfileShowsAll = false
	t.Cleanup(func() { component.ProfileShowsAll = true })
	got := profileSearched("screen", []byte(`<div class="in"><label for="font">a</label><select id="font"><option>b</option></select>`+
		`<input name="font_count"><p class="note">c</p><p><label><input name="stylecycle">d</label></p><label>e</label><ul class="swipe-list"><li>f</li></ul>`+
		`<p class="note">g</p><p><label><input name="volumeswipe">keep</label></p><h4>h</h4><p>i</p></div>`))
	if text := cardText(got); text != "keep" {
		t.Errorf("left %q, want keep", text)
	}
}
