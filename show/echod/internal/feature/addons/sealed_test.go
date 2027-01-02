package addons

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/internal/lib/sandbox"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// sealingRig is an installed browser add-on's isolation, with the programs it starts kept instead of
// run. ends is how each started program ends; nil keeps it running until it is stopped.
type sealingRig struct {
	i       *isolation
	dir     string
	started []spec
	ends    func(spec) *error
}

func newSealingRig(t *testing.T, version string) *sealingRig {
	t.Helper()
	if wasmHost {
		t.Skip("a Panel boxes no program, so there is none to seal: its add-ons are wasm modules")
	}
	world := isolationWorld(t, nil)
	oldStart, oldChown := start, chown
	t.Cleanup(func() { start, chown = oldStart, oldChown })
	chown = func(string, *cred) {}
	rules := newRuleTables()
	fw := newFirewall(rules.run)
	fw.list = rules.list
	r := &sealingRig{dir: filepath.Join(world, "reverbox-view"), ends: func(spec) *error { var ok error; return &ok }}
	for _, d := range []string{"bin", "state"} {
		if err := os.MkdirAll(filepath.Join(r.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	start = func(sp spec) (process, error) {
		r.started = append(r.started, sp)
		p := &fakeProc{spec: sp, pid: 100 + len(r.started), done: make(chan struct{})}
		if end := r.ends(sp); end != nil {
			p.exit(*end)
		}
		return p, nil
	}
	lf, err := openLog(filepath.Join(world, "log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lf.Close() })
	m := &Manager{fw: fw, box: newBoxes()}
	a := &addon{dir: r.dir}
	man := catalog.Manifest{ID: "reverbox-view", Capabilities: []string{addonapi.CapPanel}}
	r.i = m.isolationFor(record{ID: "reverbox-view", Version: version, UID: 30001}, man, a, &cred{UID: 30001, GID: 30001}, lf)
	t.Cleanup(r.i.end)
	return r
}

func (r *sealingRig) start(t *testing.T, ctx context.Context) error {
	t.Helper()
	sp := spec{ID: "reverbox-view", Cred: &cred{UID: 30001, GID: 30001}, Env: []string{"A=1"}}
	_, err := r.i.start(ctx, &sp)
	if len(sp.Env) != 1 {
		t.Errorf("the start added to the next one's environment: %v", sp.Env)
	}
	return err
}

func bound(c *sandbox.Config, path string) (sandbox.Bind, bool) {
	n := slices.IndexFunc(c.Root.Binds, func(b sandbox.Bind) bool { return b.Path == path })
	if n < 0 {
		return sandbox.Bind{}, false
	}
	return c.Root.Binds[n], true
}

func TestSealedProgram(t *testing.T) {
	r := newSealingRig(t, "0.6.0")
	if err := r.start(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	sealed := filepath.Join(r.dir, sealedName)
	if len(r.started) != 2 {
		t.Fatalf("%d programs started, want the unpacking and the add-on", len(r.started))
	}
	unpack, run := r.started[0], r.started[1]
	for _, want := range []string{addonapi.EnvPrepare + "=1", addonapi.EnvSealed + "=" + sealed} {
		if !slices.Contains(unpack.Env, want) {
			t.Errorf("the unpacking has no %s: %v", want, unpack.Env)
		}
	}
	if !unpack.Box.NoNetwork || !unpack.Box.Strict {
		t.Errorf("the unpacking's box: network shut %t, strict %t", unpack.Box.NoNetwork, unpack.Box.Strict)
	}
	if b, ok := bound(unpack.Box, sealed); !ok || !b.Write {
		t.Errorf("the unpacking cannot write the sealed folder: %+v %t", b, ok)
	}
	if _, ok := bound(unpack.Box, filepath.Join(RunDir, "reverbox-view")); ok || unpack.Box.Root.DRM {
		t.Error("the unpacking has the add-on's sockets or the screen")
	}
	if slices.ContainsFunc(run.Env, func(e string) bool { return strings.HasPrefix(e, addonapi.EnvPrepare) }) {
		t.Errorf("the add-on itself is told to unpack: %v", run.Env)
	}
	if !slices.Contains(run.Env, addonapi.EnvSealed+"="+sealed) {
		t.Errorf("the add-on is not told where its program is: %v", run.Env)
	}
	if b, ok := bound(run.Box, sealed); !ok || b.Write || !b.Exec {
		t.Errorf("the add-on has its program as %+v (%t), want read-only and executable", b, ok)
	}
}

func TestSealedFromItsVersionOn(t *testing.T) {
	r := newSealingRig(t, "0.5.1")
	left := filepath.Join(r.dir, sealedName, "browser-0011")
	if err := os.MkdirAll(left, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.start(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.started) != 1 || slices.ContainsFunc(r.started[0].Env, func(e string) bool { return strings.HasPrefix(e, "TECHO5_ADDON_SEALED") }) {
		t.Fatalf("a version from before the sealed folder: %d starts, %v", len(r.started), r.started[0].Env)
	}
	if _, err := os.Stat(filepath.Join(r.dir, sealedName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder a newer version left is still there: %v", err)
	}
}

func TestSealedSwitchedOff(t *testing.T) {
	r := newSealingRig(t, "0.6.0")
	if err := os.MkdirAll(filepath.Join(r.dir, sealedName, "browser-0011"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(offFile, []byte("reverbox-view\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.start(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.started) != 1 || r.started[0].Box != nil || len(r.started[0].Env) != 1 {
		t.Fatalf("switched off: %d starts, box %v, env %v", len(r.started), r.started[0].Box, r.started[0].Env)
	}
	if _, err := os.Stat(filepath.Join(r.dir, sealedName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder the add-on could now write is kept: %v", err)
	}
}

func TestSealedUnpackingFails(t *testing.T) {
	r := newSealingRig(t, "0.6.0")
	r.ends = func(spec) *error { err := errors.New("exit status 1"); return &err }
	err := r.start(t, context.Background())
	var setup *sandbox.SetupError
	if !errors.As(err, &setup) || len(r.started) != 1 {
		t.Fatalf("after a failed unpacking: %v, %d starts", err, len(r.started))
	}
	if why := r.i.gaveUp("stopped"); !strings.Contains(why, "could not be prepared") {
		t.Errorf("the card would say %q", why)
	}
}

func TestSealedUnpackingStops(t *testing.T) {
	r := newSealingRig(t, "0.6.0")
	r.ends = func(spec) *error { return nil } // runs until it is stopped
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if err := r.start(t, ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped while unpacking: %v", err)
	}
	old := prepareMost
	t.Cleanup(func() { prepareMost = old })
	prepareMost = 50 * time.Millisecond
	if err := r.start(t, context.Background()); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Fatalf("an unpacking without end: %v", err)
	}
	if len(r.started) != 2 {
		t.Errorf("%d starts, want only the two unpackings", len(r.started))
	}
}
