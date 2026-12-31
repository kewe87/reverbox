//go:build reverbox

package setup

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// The edition has no Realtime voice card: the day's limit for add-on conversations is set on the add-on's
// card, and its note sends nobody to a card that is not there.
func TestAddonTalkDailyLimit(t *testing.T) {
	was, wasReady := addonTalks, addonTalkReady
	t.Cleanup(func() { addonTalks, addonTalkReady = was, wasReady })
	addonTalks = func(string) bool { return true }
	addonTalkReady = func(string) (bool, string) { return true, "" }
	f, c := in(t)
	if err := config.Set().Wake(0).ID("one"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Realtime().Set("openai", "", "", "", 30); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Realtime().SetKey("sk-secret"); err != nil {
		t.Fatal(err)
	}
	card := func() string {
		w := httptest.NewRecorder()
		addonTalk(w, "tok", addons.Status{ID: "chat"})
		return w.Body.String()
	}
	save := func(minutes string, slot bool) string {
		v := url.Values{"what": {"addon-talk"}, "id": {"chat"}}
		if minutes != "" {
			v.Set("minutes", minutes)
		}
		if slot {
			v.Set("slot0", "yes")
		}
		return post(t, f, c, v).Query().Get("problem")
	}

	got := card()
	if !strings.Contains(got, `name="minutes"`) || !strings.Contains(got, `value="30"`) || strings.Contains(got, "Realtime voice") {
		t.Fatalf("the card: %s", got)
	}
	for _, lang := range []string{"en", "ca", "ca-valencia", "de", "es", "fr", "gl", "it", "ja", "nl", "pl", "ro", "tr"} {
		note := locale.Text(lang, "reverbox_addons_talk_note")
		if note == "reverbox_addons_talk_note" || lang != "en" && note == locale.Text("en", "reverbox_addons_talk_note") {
			t.Errorf("%s: no note of its own", lang)
		}
		if card := locale.Text(lang, "web_realtime_title"); strings.Contains(note, card) {
			t.Errorf("%s: the note names the card %q", lang, card)
		}
	}

	if p := save("45", true); p != "" {
		t.Fatal(p)
	}
	rt := config.Get().Realtime
	if rt.Daily() != 45 || rt.Provider != "openai" || rt.Key != "sk-secret" || config.Get().Wake.Slot(0).Talk != "chat" {
		t.Fatalf("saved: %d %q %q %q", rt.Daily(), rt.Provider, rt.Key, config.Get().Wake.Slot(0).Talk)
	}
	if got := card(); !strings.Contains(got, `value="45"`) {
		t.Errorf("shown after: %s", got)
	}
	// A page from before an update sends none.
	if p := save("", true); p != "" || config.Get().Realtime.Daily() != 45 {
		t.Errorf("without the field: %q, %d", p, config.Get().Realtime.Daily())
	}
	// What is out of range is refused, and nothing else of the form is taken.
	for _, bad := range []string{"0", "601", "-1", "ten"} {
		if p := save(bad, false); p == "" || config.Get().Realtime.Daily() != 45 || config.Get().Wake.Slot(0).Talk != "chat" {
			t.Errorf("%q: %q, %d, %q", bad, p, config.Get().Realtime.Daily(), config.Get().Wake.Slot(0).Talk)
		}
	}
}
