//go:build reverbox && linux

package addons

import (
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// On Linux 6.1 the card says what the way out is, in German on a German screen; another kernel that
// cannot hold one user's traffic is not told to get one it has.
func TestTheCardSaysLinux618WhereTheKernelCannotHold(t *testing.T) {
	was := kernelRelease
	t.Cleanup(func() { kernelRelease = was })
	for _, tc := range []struct{ release, lang, want string }{
		{"6.1.158\n", "en", "needs Linux 6.18"},
		{"6.1.158\n", "de", "braucht das Gerät Linux 6.18"},
		{"6.18.71\n", "en", ""},
	} {
		kernelRelease = func() string { return tc.release }
		if got := holdRemedy(tc.lang); tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%q on %q: %q", tc.lang, tc.release, got)
		}
	}

	kernelRelease = func() string { return "6.1.158" }
	isolationWorld(t, nil)
	i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	tables.noOwner[tools[0]] = true
	err := i.begin()
	if err == nil {
		i.end()
		t.Fatal("it starts where its network cannot be held")
	}
	i.failed(err)
	state, _ := i.m.box.state("a")
	for where, text := range map[string]string{"the card": state.Problem, "giving up": i.gaveUp("")} {
		if !strings.Contains(text, "cannot hold one user's traffic") || !strings.Contains(text, "Linux 6.18") {
			t.Errorf("%s says %q", where, text)
		}
	}
}
