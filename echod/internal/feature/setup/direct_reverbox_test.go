//go:build reverbox

package setup

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// directShipped is what the edition itself has: read before the tests' rig changes it.
var directShipped = config.DirectBuilt

// The shared cards' tests cover a slot set for realtime voice as the original has it. The cards that set
// up answering without Home Assistant are not shipped.
func init() {
	config.DirectBuilt = true
	notOnThePage = []string{`<span class="ttl">Voice assistant</span>`, `<span class="ttl">Realtime voice</span>`}
}

// A wake word a build with realtime voice saved for it can be given to a contact here: there is no card
// to take realtime voice off it.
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
	w := httptest.NewRecorder()
	wakeCallSection(w, "tok")
	body := w.Body.String()
	_, first, ok := strings.Cut(body, `name="call0"`)
	if first, _, _ = strings.Cut(first, ">"); !ok || strings.Contains(first, "disabled") {
		t.Errorf("the slot cannot be chosen:\n%s", body)
	}
	if err := config.Set().Wake(0).CallContact("kitchen"); err != nil {
		t.Fatal(err)
	}
	if !config.Get().Wake.Words[0].Realtime {
		t.Error("the saved setting was changed")
	}
}
