package voice

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/wakeword"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wake"
)

// A word saved on Amazon's engine, where the engine is not there: the built-in word of the same name is
// listened for, or another stands in, and the second word stays the second. The saved choice is not
// written over.
func TestASavedVendorWordWithoutItsEngine(t *testing.T) {
	models := []wake.Model{
		{ID: wake.DefaultModel, Phrase: "Okay Nabu"},
		{ID: "alexa", Phrase: "Alexa"},
		{ID: "hey_jarvis", Phrase: "Hey Jarvis"},
	}
	const amazon, other = "vendor_alexa", "vendor_ziggy"
	for _, tc := range []struct {
		name          string
		saved         []string
		want, unheard []string
	}{
		{"namesake", []string{amazon, ""}, []string{"alexa"}, []string{"", ""}},
		{"namesake, second word", []string{amazon, "hey_jarvis"}, []string{"alexa", "hey_jarvis"}, []string{"", ""}},
		{"namesake in slot 2", []string{"hey_jarvis", amazon}, []string{"hey_jarvis", "alexa"}, []string{"", ""}},
		{"no namesake", []string{other, ""}, []string{wake.DefaultModel}, []string{other, ""}},
		{"no namesake, second word stays second", []string{other, "hey_jarvis"},
			[]string{wake.DefaultModel, "hey_jarvis"}, []string{other, ""}},
		{"no namesake in slot 2", []string{"hey_jarvis", other}, []string{"hey_jarvis"}, []string{"", other}},
		{"namesake already the second word", []string{amazon, "alexa"},
			[]string{wake.DefaultModel, "alexa"}, []string{amazon, ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
			for slot, id := range tc.saved {
				if err := config.Set().Wake(slot).Choice(id, ""); err != nil {
					t.Fatal(err)
				}
			}
			if got := activeWakeWords(models, wakeword.Slots); !slices.Equal(got, tc.want) {
				t.Errorf("listening for %q, want %q", got, tc.want)
			}
			if got := UnheardVendorWords(models); !slices.Equal(got, tc.unheard) {
				t.Errorf("unheard %q, want %q", got, tc.unheard)
			}
			for slot, id := range tc.saved {
				if got := config.Get().Wake.Slot(slot).ID; got != id {
					t.Errorf("slot %d saved as %q, was %q", slot+1, got, id)
				}
			}
		})
	}
}
