package setup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/emptyroom"
)

// The empty room's switches on the page: off to begin with, saved both ways, left alone by a page that
// does not send them, and the mute offered only where it can be given back.
func TestEmptyRoomFromThePage(t *testing.T) {
	t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))

	save := func(choice string) {
		t.Helper()
		v := url.Values{"followup": {"0"}, "followups": {"0"}}
		if choice != "" {
			v.Set("emptyroom", choice)
			v.Set("emptymute", choice)
		}
		r := httptest.NewRequest(http.MethodPost, "/setup/save", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if problem := saveListening(r); problem != "" {
			t.Fatal(problem)
		}
	}
	can := emptyroom.Get().CanMute()
	for _, c := range []struct {
		choice string
		on     bool
	}{{"", false}, {"on", true}, {"", true}, {"off", false}} {
		save(c.choice)
		w := config.Get().Wake
		if w.IgnoreEmptyRoom != c.on || w.MuteEmptyRoom != (c.on && can) {
			t.Fatalf("after %q: ignore %v, mute %v", c.choice, w.IgnoreEmptyRoom, w.MuteEmptyRoom)
		}
		page := httptest.NewRecorder()
		listeningSection(page, "")
		if got := strings.Contains(page.Body.String(), `name="emptymute"`); got != can {
			t.Errorf("the mute switch on the page: %v, offered %v", got, can)
		}
		if !strings.Contains(page.Body.String(), `name="emptyroom"`) {
			t.Error("the wake word switch is not on the page")
		}
	}
}
