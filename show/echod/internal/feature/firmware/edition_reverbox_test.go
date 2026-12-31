//go:build reverbox && !dot && !spot && !panel

package firmware

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// No release, or one without this device's package, is no update and no failed check; an older one is
// not put on the card as the latest.
func TestReverboxNothingForThisDevice(t *testing.T) {
	u := Get()
	saved, version := fetchManifest, layout.Version
	t.Cleanup(func() {
		fetchManifest, layout.Version = saved, version
		u.SourceChanged()
	})
	layout.Version = "v2026.12.5-test1"
	answer := func(m update.Manifest, err error) {
		fetchManifest = func(context.Context, update.Channel) (update.Manifest, error) { return m, err }
	}
	file := update.Binary{URL: "https://example/x", SHA256: strings.Repeat("a", 64), Size: 1}

	answer(update.Manifest{}, fmt.Errorf("%w: 404", update.ErrNoRelease))
	if err := u.CheckNow(context.Background()); err != nil || !u.NoPackage() || u.Offered() != "" {
		t.Errorf("no release: err %v, said %v, offered %q", err, u.NoPackage(), u.Offered())
	}
	echo := update.Manifest{Version: "v2026.12.6", Binaries: map[string]update.Binary{"arm-dot": file}}
	answer(echo, nil)
	if err := u.CheckNow(context.Background()); err != nil || !u.NoPackage() || u.Offered() != "" {
		t.Errorf("another device's release: err %v, said %v, offered %q", err, u.NoPackage(), u.Offered())
	}
	if got := u.state(echo).LatestVersion; got != layout.Version {
		t.Errorf("another device's release is on the card as %s", got)
	}
	if got := u.state(update.Manifest{Version: "v2026.12.4"}).LatestVersion; got != layout.Version {
		t.Errorf("an older release is on the card as %s", got)
	}
}
