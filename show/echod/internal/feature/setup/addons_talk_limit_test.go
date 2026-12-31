//go:build !reverbox

package setup

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
)

// With a Realtime voice card the day's limit is set there, and an add-on's card neither shows nor takes it.
func TestAddonTalkLeavesTheDailyLimit(t *testing.T) {
	was, wasReady := addonTalks, addonTalkReady
	t.Cleanup(func() { addonTalks, addonTalkReady = was, wasReady })
	addonTalks = func(string) bool { return true }
	addonTalkReady = func(string) (bool, string) { return true, "" }
	f, c := in(t)

	w := httptest.NewRecorder()
	addonTalk(w, "tok", addons.Status{ID: "chat"})
	if got := w.Body.String(); strings.Contains(got, `name="minutes"`) || !strings.Contains(got, "Realtime voice") {
		t.Errorf("the card: %s", got)
	}
	v := url.Values{"what": {"addon-talk"}, "id": {"chat"}, "minutes": {"45"}}
	if p := post(t, f, c, v).Query().Get("problem"); p != "" || config.Get().Realtime.Daily() != config.DefaultDailyMinutes {
		t.Errorf("saved: %q, %d", p, config.Get().Realtime.Daily())
	}
}
