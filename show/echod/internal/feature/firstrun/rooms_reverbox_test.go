//go:build reverbox

package firstrun

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The rooms offered are in the screen's language, with Other last as the code knows it.
func TestRoomsInTheScreensLanguage(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if got := RoomsNow(); !slices.Equal(got, Rooms) {
		t.Errorf("English: %v", got)
	}
	if err := config.Set().Screen().Language("de"); err != nil {
		t.Fatal(err)
	}
	got := RoomsNow()
	if len(got) != len(Rooms) || got[0] != "Küche" || got[len(got)-1] != "Other" {
		t.Errorf("German: %v", got)
	}
}
