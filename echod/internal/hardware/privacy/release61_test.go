//go:build dot

package privacy

import (
	"os"
	"path/filepath"
	"testing"
)

// The software mute comes off again, and a mute the button made stays: the empty room takes back only
// its own.
func TestReleaseOwnOnTheSixOneDriver(t *testing.T) {
	dir := t.TempDir()
	wasState, wasLamp := state61, lamp61
	state61, lamp61 = filepath.Join(dir, "privacy_state"), filepath.Join(dir, "mute_lamp")
	t.Cleanup(func() { state61, lamp61 = wasState, wasLamp })
	put := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	muted := func() bool {
		t.Helper()
		on, err := driver61{}.Get()
		if err != nil {
			t.Fatal(err)
		}
		return on
	}

	var line Mute = driver61{}
	r, ok := line.(Releaser)
	if !ok {
		t.Fatal("the 6.1 driver cannot give back a mute of its own")
	}

	put(state61, "0")
	put(lamp61, "0")
	if err := line.Set(true); err != nil || !muted() {
		t.Fatalf("not muted: %v", err)
	}
	if err := r.ReleaseOwn(); err != nil || muted() {
		t.Fatalf("still muted after ReleaseOwn: %v", err)
	}

	// The button's mute beside the software one: only the software one goes, and that is no failure.
	put(state61, "1")
	put(lamp61, "1")
	if err := r.ReleaseOwn(); err != nil {
		t.Fatal(err)
	}
	if lamp, _ := reads(lamp61, "1"); lamp {
		t.Error("the software mute was left on")
	}
	if !muted() {
		t.Error("the button's mute was lifted")
	}
}

// A write that fails with nobody at the button is a failure to be told: the microphones stay cut.
func TestReleaseOwnSaysWhenItFails(t *testing.T) {
	dir := t.TempDir()
	wasState, wasLamp := state61, lamp61
	state61, lamp61 = filepath.Join(dir, "privacy_state"), filepath.Join(dir, "missing", "mute_lamp")
	t.Cleanup(func() { state61, lamp61 = wasState, wasLamp })
	if err := os.WriteFile(state61, []byte("0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (driver61{}).ReleaseOwn(); err == nil {
		t.Fatal("a release that did not happen said it did")
	}
}
