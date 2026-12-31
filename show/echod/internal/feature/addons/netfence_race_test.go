package addons

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
)

// Add-ons started at once share the firewall's tables, and the chain the owner match is tried in: one
// must never read the other's clean-up as a kernel that cannot hold a user's traffic.
func TestTwoStartsAtOnceAreBothFenced(t *testing.T) {
	isolationWorld(t, nil)
	first, tables := box(t, profileFor("reverbox-view", nil), catalog.Manifest{ID: "reverbox-view"}, "", "")
	second, _ := box(t, profileFor("reverbox-youtube", nil), catalog.Manifest{ID: "reverbox-youtube"}, "", "")
	second.m, second.uid = first.m, first.uid+1
	// A command takes its while, so the two starts' commands come in every order.
	first.m.fw.run = func(tool string, args ...string) error {
		time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
		return tables.run(tool, args...)
	}
	for round := range 50 {
		var wg sync.WaitGroup
		for _, i := range []*isolation{first, second} {
			wg.Go(func() {
				var sp spec
				sp.Box = &sandbox.Config{}
				if err := i.begin(&sp); err != nil {
					t.Errorf("round %d, %s: %v", round, i.id, err)
					return
				}
				if len(i.missing) > 0 {
					t.Errorf("round %d, %s lacks: %v", round, i.id, i.missing)
				}
			})
		}
		wg.Wait()
		for _, i := range []*isolation{first, second} {
			for _, tool := range tools {
				out, _ := tables.chain(tool, "OUTPUT")
				jump := "-m owner --uid-owner " + strconv.Itoa(int(i.uid)) + " -j " + netChain + strconv.Itoa(int(i.uid))
				if !slices.Contains(out, jump) {
					t.Errorf("round %d: %s runs unfenced by %s: %q", round, i.id, tool, out)
				}
			}
			i.end()
		}
		if t.Failed() {
			return
		}
	}
}
