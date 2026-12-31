//go:build reverbox

package detect

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/lib/wake"
)

// vendorWord is a word of Amazon's engine as a build that carries it saves one.
func vendorWord() wake.Model {
	return wake.Model{ID: wake.VendorPrefix + "alexa", Phrase: "Alexa", Kind: wake.KindVendor}
}

// A device saved with Amazon's word, on a build without the engine, is not left deaf: no list holds the
// word, and another listens in its place with the reason said.
func TestASavedVendorWordDoesNotLeaveTheDeviceDeaf(t *testing.T) {
	d, _ := restoring(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, wake.DefaultModel+".tflite"), []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.lib = wake.NewLibrary(dir)
	d.wakeProblem = newWakeProblemEntity()
	if got := d.loadLocked([]string{vendorWord().ID}); !slices.Equal(got, []string{wake.DefaultModel}) {
		t.Errorf("running %v", got)
	}
	if got := d.wakeProblem.Get(); !strings.Contains(got, errVendorNotSetUp.Error()) {
		t.Errorf("problem says %q", got)
	}
}

// The saved selection is loaded as it is at a start (voice.SavedWakeWords): where another word stands in
// for Amazon's, Wake word problem says which saved word is gone, the second word stays in the second slot,
// and a word chosen since says nothing about the one it takes the place of.
func TestAReplacedSavedVendorWordIsSaid(t *testing.T) {
	d, _ := restoring(t)
	dir := t.TempDir()
	for _, id := range []string{wake.DefaultModel, "alexa", "alfred"} {
		if err := os.WriteFile(filepath.Join(dir, id+".tflite"), []byte("model"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d.lib = wake.NewLibrary(dir)
	d.wakeProblem = newWakeProblemEntity()
	start := func(first, second string) []string {
		t.Cleanup(config.UseWithRestore(filepath.Join(t.TempDir(), "state.json")))
		for slot, id := range []string{first, second} {
			if err := config.Set().Wake(slot).Choice(id, ""); err != nil {
				t.Fatal(err)
			}
		}
		return d.loadLocked(voice.SavedWakeWords(d.library().AssistantModels()))
	}

	if got := start("vendor_computer", "alfred"); !slices.Equal(got, []string{wake.DefaultModel, "alfred"}) {
		t.Errorf("running %v", got)
	}
	if got := d.wakeProblem.Get(); !strings.Contains(got, "Wake word 1 (vendor_computer): "+errVendorNotSetUp.Error()) {
		t.Errorf("problem says %q", got)
	}
	d.loadLocked([]string{"alfred"})
	if got := d.wakeProblem.Get(); strings.Contains(got, "vendor_computer") {
		t.Errorf("after another choice the problem still says %q", got)
	}
	if got := start("vendor_alexa", "alfred"); !slices.Equal(got, []string{"alexa", "alfred"}) {
		t.Errorf("running %v", got)
	}
	if got := d.wakeProblem.Get(); strings.Contains(got, "vendor_") {
		t.Errorf("a word with a namesake says %q", got)
	}
}
