package addons

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// probeBox is an add-on held to the network, with an iptables whose owner rules fail as fail says.
func probeBox(t *testing.T, fail func(tool string, args []string) error) (*isolation, *ruleTables) {
	t.Helper()
	isolationWorld(t, nil)
	was := fenceRetry
	t.Cleanup(func() { fenceRetry = was })
	fenceRetry = 0
	i, tables := box(t, netManifest("a", nil, addonapi.CapNetDevice))
	i.m.fw.run = func(tool string, args ...string) error {
		if err := fail(tool, args); err != nil {
			return err
		}
		return tables.run(tool, args...)
	}
	return i, tables
}

func isProbe(args []string) bool {
	return args[0] == "-A" && args[1] == netProbe && slices.Contains(args, "owner")
}

var errBusy = errors.New("exit status 4: Another app is currently holding the xtables lock.")

func TestAFailureForTheMomentIsTriedAgain(t *testing.T) {
	for name, hits := range map[string]func([]string) bool{
		"the probe": isProbe,
		"the rules": func(args []string) bool { return args[0] == "-N" && strings.HasPrefix(args[1], netChainNew) },
	} {
		t.Run(name, func(t *testing.T) {
			left := fenceTries - 1
			i, _ := probeBox(t, func(_ string, args []string) error {
				if left > 0 && hits(args) {
					left--
					return errBusy
				}
				return nil
			})
			if err := i.begin(); err != nil {
				t.Fatal(err)
			}
			defer i.end()
			if left != 0 || !i.byUser[tools[0]] || !i.m.fw.fenceHolds(tools[0], i.uid) {
				t.Errorf("failures left %d, holds %v", left, i.byUser)
			}
		})
	}
}

func TestAFailureThatStaysFailsTheStart(t *testing.T) {
	gone := errors.New("iptables: No chain/target/match by that name.")
	for name, fail := range map[string]func(string, []string) error{
		"the lock is never free": func(_ string, args []string) error {
			if isProbe(args) {
				return errBusy
			}
			return nil
		},
		// Taken out from under it each time: the same words as for a missing match.
		"the probe's chain goes": func(_ string, args []string) error {
			if args[0] == "-A" && args[1] == netProbe {
				return gone
			}
			return nil
		},
		"only IPv6 fails": func(tool string, args []string) error {
			if tool == tools[1] && isProbe(args) {
				return errBusy
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			was := ipv6There
			t.Cleanup(func() { ipv6There = was })
			ipv6There = func() bool { return true }
			i, tables := probeBox(t, fail)
			err := i.begin()
			var u *unheld
			if !errors.As(err, &u) || !strings.Contains(u.reason, "could not be checked") {
				t.Fatalf("started anyway: %v", err)
			}
			for _, tool := range tools {
				if out, _ := tables.chain(tool, "OUTPUT"); len(out) != 1 {
					t.Errorf("%s rules left: %q", tool, out)
				}
			}
		})
	}
}

// What is really not there is said to be lacking, as before.
func TestWhatIsNotThereIsSaidToBeLacking(t *testing.T) {
	for name, fail := range map[string]func(string, []string) error{
		"no tool": func(tool string, _ []string) error { return fmt.Errorf("%s: %w", tool, exec.ErrNotFound) },
		"no table": func(string, []string) error {
			return errors.New("can't initialize iptables table `filter': Table does not exist (do you need to insmod?)")
		},
		"no owner match": func(_ string, args []string) error {
			if isProbe(args) {
				return errors.New("iptables: No chain/target/match by that name.")
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			i, _ := probeBox(t, fail)
			err := i.begin()
			if err == nil || !strings.Contains(err.Error(), "cannot be restricted") {
				i.end()
				t.Errorf("started: %v", err)
			}
		})
	}
}
