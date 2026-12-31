package setup

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/buttons"
)

// allPages is every page a browser can be given: the one for a browser not let in, first run's, and
// each tab of a browser that is in.
func allPages(t *testing.T) map[string]string {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	SetScreen(&ScreenChoices{Styles: []string{"Classic"}, Current: func() int { return 0 }, Choose: func(int) {}})
	t.Cleanup(func() { SetScreen(nil) })
	f := build()
	f.Open()

	locked := httptest.NewRecorder()
	f.lockedPage(locked, false, "")
	first := httptest.NewRecorder()
	firstRunForm(first, "token", "", false)
	pages := map[string]string{"locked": locked.Body.String(), "first run": first.Body.String()}

	c := ask(t, f)
	f.button(buttons.Event{Name: buttons.Action, Kind: buttons.Tap})
	for _, tab := range shownTabs() {
		r := httptest.NewRequest(http.MethodGet, "/setup?tab="+tab.id, nil)
		r.AddCookie(c)
		w := httptest.NewRecorder()
		f.serve(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", tab.id, w.Code)
		}
		pages[tab.id] = w.Body.String()
	}
	return pages
}
