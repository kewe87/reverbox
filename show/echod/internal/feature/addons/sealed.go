package addons

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
	"github.com/HuskerMinion/techo5/echod/internal/update"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// A sealed program folder: an add-on that unpacks what it runs (a browser's engine) does so in a start
// of its own before each real one, in a box with no network and no page, and the real run has the
// folder read-only. What a page gets the browser to do can then change its profile, not its program.
// docs/addon-api.md, "Isolation".

// sealedName is that folder in the add-on's folder, beside state and not in it.
const sealedName = "sealed"

// sealedSince is, by add-on, the first version that unpacks into the sealed folder when it is told to.
// Pinned like pinned: a manifest that asked for it would be refused by older firmware.
var sealedSince = map[string]string{"reverbox-view": "0.6.0", "reverbox-youtube": "0.1.0"}

// prepareMost is how long the unpacking may take; a variable, for tests.
var prepareMost = 10 * time.Minute

// keptMB is what the add-on in dir keeps on storage: its state, and what it unpacked into its sealed
// folder, which was in its state before it had one.
func keptMB(dir string) int64 {
	kept := max(duMB(filepath.Join(dir, "state")), 0)
	if sealed := filepath.Join(dir, sealedName); isRealDir(sealed) {
		kept += max(duMB(sealed), 0)
	}
	return kept
}

// sealedFolder is the folder a version of an add-on in a strict box gets, or "".
func sealedFolder(dir, id, version string, prof boxProfile) string {
	since, ok := sealedSince[id]
	if !ok || !prof.strict || update.Newer(since, version) {
		return ""
	}
	return filepath.Join(dir, sealedName)
}

// sealing is the box of the run that unpacks: its program, its state (to take out what a version before
// unpacked there) and the sealed folder, with no network and none of its sockets.
func (i *isolation) sealing() *sandbox.Config {
	return &sandbox.Config{Strict: true, NoNetwork: true, Root: &sandbox.Root{
		At: filepath.Join(RunDir, ".sandbox-root"),
		Binds: []sandbox.Bind{
			{Path: i.bin, Exec: true},
			{Path: i.state, Write: true},
			{Path: i.sealed, Write: true},
		},
		TmpMB: 16, ShmMB: 16,
		Files: i.userFiles(),
	}}
}

// prepare runs the unpacking to its end. It is stopped with the add-on, and after prepareMost.
func (i *isolation) prepare(ctx context.Context, sp spec) error {
	sp.Box, sp.Boxed = i.sealing(), nil
	sp.Env = append(slices.Clone(sp.Env), addonapi.EnvPrepare+"=1")
	i.lf.Note("preparing its program")
	p, err := start(sp)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- p.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		p.Stop()
		<-done
		err = ctx.Err()
	case <-time.After(prepareMost):
		p.Stop()
		<-done
		err = fmt.Errorf("it did not finish within %v", prepareMost)
	}
	cleanUp(sp.Cred, i.id) // nothing of it runs beside what comes next
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return &sandbox.SetupError{Reason: "its program could not be prepared: " + err.Error()}
}
