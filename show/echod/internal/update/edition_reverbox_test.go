//go:build reverbox && !dot && !spot && !panel

package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The edition follows its own releases with its own key; the add-on catalog keeps TECHO5's.
func TestReverboxFollowsItsOwnReleases(t *testing.T) {
	for _, c := range Channels() {
		if !strings.HasPrefix(c.URL(), "https://github.com/kewe87/reverbox/releases/") {
			t.Errorf("%s: %s", c.Label(), c.URL())
		}
	}
	if got := realManifestKey(); got != "O+W5g4l/IhZ5hn9h2ayOLbXMpSfXsNK3YzT+MhoAVDM=" || got == releaseKey {
		t.Errorf("releases are checked against %s", got)
	}
	if releaseKey != "KVUuQUbhyKwPBbIneqFEvXYSI+3Hkfu/heCTy5YNVMk=" {
		t.Errorf("the catalog's key changed: %s", releaseKey)
	}
}

// The rescue system takes releases by the same key as the updater, not the catalog's.
func TestReverboxReleaseKey(t *testing.T) {
	was := manifestKey
	t.Cleanup(func() { manifestKey = was })
	manifestKey = realManifestKey
	if got := ReleaseKey(); got != realManifestKey() {
		t.Errorf("the rescue system believes %s", got)
	}
}

// A release signed with TECHO5's key, or any key but the edition's, is refused; a channel with no
// release is no release; a manifest without its signature stays a failure.
func TestReverboxRefusesOtherKeys(t *testing.T) {
	seed, pub := testKey(t)
	otherSeed, _ := testKey(t)
	body, _ := json.Marshal(Manifest{Version: "v2026.12.5", Binaries: map[string]Binary{
		arch: {URL: "https://example/echod", SHA256: strings.Repeat("a", 64), Size: 1},
	}})
	var sig string
	published := true
	mux := http.NewServeMux()
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		if !published {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/manifest.json.sig", func(w http.ResponseWriter, r *http.Request) {
		if sig == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(sig))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	restoreKey, restoreClock, restoreURL, restoreManifest := releaseKey, clockSet, channelURL, manifestKey
	t.Cleanup(func() {
		releaseKey, clockSet, channelURL, manifestKey = restoreKey, restoreClock, restoreURL, restoreManifest
	})
	manifestKey = func() string { return pub }
	clockSet = func() bool { return true }
	channelURL = func(Channel) string { return srv.URL + "/manifest.json" }

	sig, _ = Sign(body, seed)
	if _, err := Fetch(context.Background(), Stable); err != nil {
		t.Fatalf("the edition's own signature: %v", err)
	}
	sig, _ = Sign(body, otherSeed)
	if _, err := Fetch(context.Background(), Stable); err == nil {
		t.Error("a release signed with another key was taken")
	}
	// The real key: a signature by a throwaway key, standing for TECHO5's, does not pass.
	manifestKey = realManifestKey
	releaseKey = pub
	sig, _ = Sign(body, seed)
	if _, err := Fetch(context.Background(), Stable); err == nil {
		t.Error("a release signed with the catalog's key was taken")
	}
	sig = ""
	if _, err := Fetch(context.Background(), Stable); err == nil || NoRelease(err) {
		t.Errorf("an unsigned manifest: %v", err)
	}
	published = false
	if _, err := Fetch(context.Background(), Stable); !NoRelease(err) {
		t.Errorf("a channel without a release: %v", err)
	}
}

// A Show takes a root filesystem published for its own board and no other; a release without one is
// not for it.
func TestReverboxTakesOnlyItsBoardsPackage(t *testing.T) {
	file := Binary{URL: "https://example/x", SHA256: strings.Repeat("a", 64), Size: 1}
	restoreArch, restoreBoard := arch, boardRootfs
	t.Cleanup(func() { arch, boardRootfs = restoreArch, restoreBoard })
	arch, boardRootfs = "arm", "cronos618"

	own := Manifest{Version: "v2026.12.5", Rootfs: map[string]Binary{"arm-cronos618": file}}
	if !own.serves(true) || NotForThisDevice(Manifest{}) {
		t.Error("its own package is not taken, or no release at all is said to be another's")
	}
	for _, key := range []string{"arm", "arm-athena", "arm-dot", "arm-donut"} {
		other := Manifest{Version: "v2026.12.5", Binaries: map[string]Binary{"arm": file, key: file}, Rootfs: map[string]Binary{key: file}}
		if other.serves(true) {
			t.Errorf("took the package keyed %s", key)
		}
	}
	// Another device's release, whole: nothing for this one, on a unit with slots and on one without.
	echo := Manifest{Version: "v2026.12.5", Binaries: map[string]Binary{"arm-dot": file}, Rootfs: map[string]Binary{"arm-dot": file}}
	if echo.serves(true) || echo.serves(false) || !NotForThisDevice(echo) {
		t.Error("an Echo's release is taken for a Show's")
	}
}

// The way from TECHO5's numbers and the interim ones to the edition's own, and never back.
func TestReverboxVersionOrder(t *testing.T) {
	order := []string{
		"v1.6.91", "v1.6.92", "v999.0.0_panelowner5-1.6.91", "v999.0.0_reverbox1-1.6.91",
		"v2026.12.4", "v2026.12.5-test1", "v2026.12.5-test2", "v2026.12.5-test10", "v2026.12.5", "v2027.1.0",
	}
	rank := map[string]int{"v999.0.0_reverbox1-1.6.91": 2, "v999.0.0_panelowner5-1.6.91": 2}
	for i := range order {
		for j := range order {
			a, b := order[i], order[j]
			if rank[a] != 0 && rank[b] != 0 {
				continue // one version to the updater: what follows the underscore is not ranked
			}
			if got, want := Newer(a, b), i > j; got != want {
				t.Errorf("Newer(%s, %s) = %v, want %v", a, b, got, want)
			}
			if got := Stale(a, b); got != (i < j) && i != j {
				t.Errorf("Stale(%s, %s) = %v", a, b, got)
			}
			if err := notOlder(a, b); (err != nil) != (i < j) {
				t.Errorf("installing %s over %s: %v", a, b, err)
			}
		}
	}
	if !errors.Is(noRelease("", ErrNotFound), ErrNoRelease) || NoRelease(noRelease("http://nas/", ErrNotFound)) {
		t.Error("an update source without a manifest is out of reach, the channel without one is no release")
	}
}
