//go:build reverbox

package detect

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
