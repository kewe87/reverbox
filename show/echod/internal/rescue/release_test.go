//go:build linux

package rescue

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// One release serves all devices: its manifest names a system for each under its own key, and each Show
// takes its own. While it has none for the Shows, that is said plainly and nothing is loaded.
func TestOneReleaseForAllDevices(t *testing.T) {
	file := func(c string) update.Binary {
		return update.Binary{URL: "https://releases.invalid/" + c, SHA256: strings.Repeat(c, 64), Size: 1000}
	}
	all := update.Manifest{Version: "v9", Rootfs: map[string]update.Binary{
		"arm-dot": file("a"), "arm-athena": file("b"), "arm-cronos618": file("c"),
	}}
	dotOnly := update.Manifest{Version: "v9", Rootfs: map[string]update.Binary{"arm-dot": file("a")}}

	was := fetchRelease
	defer func() { fetchRelease = was }()
	for board, own := range map[string]string{"athena": "b", "cronos": "c"} {
		g := show(t, board)
		there := wanted(all, g.p)
		if fw, ok := there[strings.Repeat(own, 64)]; !ok || len(there) != 1 || fw.Kind != KindSystem {
			t.Fatalf("%s: of the common release it takes %+v", board, there) // or the fetch below would download
		}

		fetchRelease = func(context.Context, string) (update.Manifest, error) { return dotOnly, nil }
		_, err := g.Fetch(t.Context(), KindSystem, nil)
		if !errors.Is(err, errNoneHere) {
			t.Fatalf("%s: a release without it: %v", board, err)
		}
		key := failure(err, "fetch")
		s := &Server{Actions: &Actions{note: note{key: key, bad: true}}}
		for lang, want := range []string{"no firmware for this device yet", "noch keine Firmware für dieses Gerät"} {
			if text, bad := s.Note(lang); !bad || !strings.Contains(text, want) {
				t.Errorf("%s: %q said as %q", board, key, text)
			}
		}
	}
}
