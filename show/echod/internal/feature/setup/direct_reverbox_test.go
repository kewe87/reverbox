//go:build reverbox

package setup

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
)

// directShipped is what the edition itself has: read before the tests' rig changes it.
var directShipped = config.DirectBuilt

// The shared cards' tests cover a slot set for realtime voice as the original has it. The cards that set
// up answering without Home Assistant are not shipped.
func init() {
	config.DirectBuilt = true
	notOnThePage = []string{`<span class="ttl">Voice assistant</span>`, `<span class="ttl">Realtime voice</span>`}
}

// A wake word a build with realtime voice saved for it can be given to an add-on or to a contact here:
// there is no card to take realtime voice off it.
func TestASavedRealtimeSlotIsFreeToChoose(t *testing.T) {
	config.DirectBuilt = directShipped
	t.Cleanup(func() { config.DirectBuilt = true })
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Wake(0).ID("okay_nabu"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Wake(0).Realtime(true); err != nil {
		t.Fatal(err)
	}
	was, wasReady := addonTalks, addonTalkReady
	t.Cleanup(func() { addonTalks, addonTalkReady = was, wasReady })
	addonTalks = func(string) bool { return true }
	addonTalkReady = func(string) (bool, string) { return true, "" }
	w := httptest.NewRecorder()
	addonTalk(w, "tok", addons.Status{ID: "chat"})
	if body := w.Body.String(); !strings.Contains(body, `name="slot0"`) || strings.Contains(body, "disabled") {
		t.Errorf("the slot cannot be chosen:\n%s", body)
	}
	if err := config.Set().Wake(0).Talk("chat"); err != nil {
		t.Fatal(err)
	}
	if !config.Get().Wake.Words[0].Realtime {
		t.Error("the saved setting was changed")
	}
}
