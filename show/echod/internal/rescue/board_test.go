//go:build linux

package rescue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/update"
)

const testRelease, testBuild = "6.18.71-techo5", "3"

// show is a Show's store and userdata: two good systems, the first one active.
func show(t *testing.T, board string) *Guard {
	t.Helper()
	b, err := ShowBoard(board, true)
	if err != nil {
		t.Fatal(err)
	}
	if board == "cronos" || board == "checkers" {
		b.KernelRelease, b.KernelBuild = testRelease, testBuild
	}
	p := ShowPaths(t.TempDir(), board, b)
	put(t, filepath.Join(p.Store, storeMarker), []byte("board="+board+"\n"))
	for _, n := range b.Set.Names {
		dir := filepath.Join(p.Store, "slots", n)
		for _, f := range b.Set.Files {
			put(t, filepath.Join(dir, f), []byte("old "+n+"\n"))
		}
		put(t, dir+".state", []byte("good\n"))
	}
	put(t, filepath.Join(p.Store, b.Set.Active), []byte(b.Set.Names[0]+"\n"))
	put(t, filepath.Join(p.Data, "techo5-linux", "keep"), nil)
	return NewGuard(p)
}

// showSystem is a root filesystem for a Show; a test leaves out or changes what it is about.
func showSystem(t *testing.T, key, release, build string) []byte {
	t.Helper()
	e := []entry{
		{name: "./sbin/init", body: "init"},
		{name: "./usr/local/bin/techo5", body: "new techo5"},
		{name: "./etc/techo5/boot.sh", body: "boot"},
		{name: "./etc/inittab", body: "tab"},
		{name: "./etc/techo5/device.conf", body: "T5_ROOTFS_KEY=" + key + "\n"},
		{name: "./etc/techo5-release", body: "techo5 v2.0.0\n"},
	}
	if release != "" {
		e = append(e, entry{name: "./etc/techo5/kernel-release", body: release + "\n"},
			entry{name: "./etc/techo5/kernel-build", body: build + "\n"},
			entry{name: "./lib/modules/" + release + "/extra/mt76x8_wlan.ko", body: "ko"},
			entry{name: "./lib/modules/" + release + "/modules.dep", body: "dep"})
	}
	return tarball(t, e...)
}

func (s signer) show(t *testing.T, key string, tree []byte) (manifest, sig []byte) {
	t.Helper()
	b := update.Binary{URL: "https://example.com/x", SHA256: sum(tree), Size: int64(len(tree))}
	manifest, err := json.Marshal(update.Manifest{Version: "v2.0.0", Binaries: map[string]update.Binary{"arm-dot": b},
		Rootfs: map[string]update.Binary{key: b}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	text, err := update.Sign(manifest, s.seed)
	if err != nil {
		t.Fatal(err)
	}
	return manifest, []byte(text)
}

// snapshot is every file below the store and userdata with what is in it.
func snapshot(t *testing.T, p Paths) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{p.Store, p.Data} {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.Mode().IsRegular() || filepath.Base(path) == ".update.lock" {
				return nil
			}
			b, err := os.ReadFile(path)
			out[path] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func unchanged(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %s changed", what, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("%s: %s appeared", what, k)
		}
	}
}

// No partition is written on a board with a screen, whatever a path says.
func TestScreenWriteLock(t *testing.T) {
	g := show(t, "athena")
	dir := t.TempDir()
	for _, f := range []string{"misc", "recovery", "node"} {
		put(t, filepath.Join(dir, f), bytes.Repeat([]byte{0xA5}, 64<<10))
	}
	// Even with paths named by mistake.
	g.p.Misc, g.p.Recovery, g.p.Ring, g.p.WmtWifi = filepath.Join(dir, "misc"), filepath.Join(dir, "recovery"), dir, filepath.Join(dir, "node")
	image := filepath.Join(g.p.Store, "image")
	put(t, image, testImage("athena", 1, 1000))
	for name, f := range map[string]func() error{
		"message":   g.PutMessage,
		"returns":   func() error { return g.PutReturns(1) },
		"misc":      func() error { return g.writeAt("x", g.p.Misc, 0, []byte("x")) },
		"no name":   func() error { return g.writeAt("x", "", 0, []byte("x")) },
		"recovery":  func() error { return g.recoveryFrom(image, 1000, "") },
		"ring":      func() error { return g.PutRing("frame", "x") },
		"access":    g.WakeAP,
		"by device": func() error { _, _, err := g.device(g.p.Recovery); return err },
	} {
		if err := f(); err == nil {
			t.Errorf("%s: went through", name)
		}
	}
	for _, f := range []string{"misc", "recovery", "node"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || !bytes.Equal(b, bytes.Repeat([]byte{0xA5}, 64<<10)) {
			t.Errorf("%s was written: %v", f, err)
		}
	}
	if p := ShowPaths("/", "athena", g.p.Screen); p.Misc != "" || p.Recovery != "" || p.Rescue != "" || p.Ring != "" || p.WmtWifi != "" {
		t.Errorf("a Show's paths name a partition or a node: %+v", p)
	}
}

func TestShowBoards(t *testing.T) {
	for _, board := range []string{"cronos", "checkers", "athena"} {
		if _, err := ShowBoard(board, true); err != nil {
			t.Error(err)
		}
	}
	for _, c := range []struct {
		board    string
		mainline bool
	}{{"cronos", false}, {"checkers", false}, {"crown", true}, {"radar", true}, {"", true}} {
		if _, err := ShowBoard(c.board, c.mainline); err == nil {
			t.Errorf("%q, mainline %v: taken", c.board, c.mainline)
		}
	}
}

// The line fits asks for has to be in the root filesystem each Show is built with.
func TestShowRootfsKeyInDeviceConf(t *testing.T) {
	for board, overlay := range map[string]string{"athena": "athena", "cronos": "cronos618", "checkers": "checkers618"} {
		s, err := ShowBoard(board, true)
		if err != nil {
			t.Fatal(err)
		}
		conf, err := os.ReadFile("../../../tools/linux/" + overlay + "/overlay/etc/techo5/device.conf")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ReplaceAll(string(conf), "\r\n", "\n"), "\nT5_ROOTFS_KEY="+s.RootfsKey+"\n") {
			t.Errorf("%s: its device.conf has no T5_ROOTFS_KEY=%s", board, s.RootfsKey)
		}
	}
}

func TestShowInstall(t *testing.T) {
	for _, c := range []struct {
		board, key, release, build, slot, active string
	}{
		{"athena", "arm-athena", "", "", "b", "active"},
		{"cronos", "arm-cronos618", testRelease, testBuild, "618b", "active618"},
		{"checkers", "arm-checkers618", testRelease, testBuild, "618b", "active618"},
	} {
		t.Run(c.board, func(t *testing.T) {
			s := testSigner(t)
			g := show(t, c.board)
			tree := showSystem(t, c.key, c.release, c.build)
			m, sig := s.show(t, c.key, tree)
			fw, err := g.Take(m, sig, bytes.NewReader(tree))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := g.Install(context.Background(), fw); err != nil {
				t.Fatal(err)
			}
			got := snapshot(t, g.p)
			at := func(f string) string { return got[filepath.Join(g.p.Store, f)] }
			if at(c.active) != c.slot+"\n" || at("slots/"+c.slot+".state") != "trial 3\n" || at("slots/"+c.slot+"/usr/local/bin/techo5") != "new techo5" {
				t.Errorf("active %q, state %q", at(c.active), at("slots/"+c.slot+".state"))
			}
			other := g.p.Screen.Set.Names[0]
			if at("slots/"+other+"/usr/local/bin/techo5") != "old "+other+"\n" || at("slots/"+other+".state") != "good\n" {
				t.Error("the system that was fine was touched")
			}
		})
	}
}

// What must not be installed leaves the store as it was.
func TestShowRefusesFirmware(t *testing.T) {
	s := testSigner(t)
	g := show(t, "cronos")
	good := showSystem(t, "arm-cronos618", testRelease, testBuild)
	other := testSigner2(t)
	for _, c := range []struct {
		name string
		tree []byte
		key  string
		sign signer
		want error
	}{
		{"another kernel", showSystem(t, "arm-cronos618", "6.18.56-techo5", testBuild), "arm-cronos618", s, errKernel},
		{"another kernel build", showSystem(t, "arm-cronos618", testRelease, "4"), "arm-cronos618", s, errKernel},
		{"no modules", showSystem(t, "arm-cronos618", "", ""), "arm-cronos618", s, errKernel},
		{"another board's system", showSystem(t, "arm-athena", testRelease, testBuild), "arm-cronos618", s, errBoard},
		{"a release for another board", good, "arm-athena", s, errFile},
		{"signed by a stranger", good, "arm-cronos618", other, errManifest},
	} {
		before := snapshot(t, g.p)
		m, sig := c.sign.show(t, c.key, c.tree)
		if _, err := g.Take(m, sig, bytes.NewReader(c.tree)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		unchanged(t, c.name, before, snapshot(t, g.p))
	}
	before := snapshot(t, g.p)
	m, _ := s.show(t, "arm-cronos618", good)
	if _, err := g.Take(m, []byte("nonsense"), bytes.NewReader(good)); !errors.Is(err, errManifest) {
		t.Errorf("a broken signature: %v", err)
	}
	// Without the signature's file at all.
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, content := range map[string][]byte{"manifest.json": m, "system.tar.gz": good} {
		f, err := w.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(content)
	}
	w.Close()
	var gone missing
	if _, err := g.receive(multipart.NewReader(&body, w.Boundary())); !errors.As(err, &gone) || len(gone) != 1 || gone[0] != partSig {
		t.Errorf("no signature: %v", err)
	}
	// The file checked is not the file installed: a swapped one is refused before the slot is emptied.
	file := filepath.Join(g.p.Store, incoming, "swapped")
	put(t, file, showSystem(t, "arm-cronos618", "6.18.56-techo5", testBuild))
	if _, err := g.InstallRootfs(context.Background(), file, "x"); !errors.Is(err, errKernel) {
		t.Errorf("a swapped file: %v", err)
	}
	os.Remove(file)
	os.Remove(filepath.Dir(file))
	unchanged(t, "after all of them", before, snapshot(t, g.p))
}

// Neither generation of the Show 5 takes the other's system, though store and kernel release look alike.
func TestShow5GenerationsStayApart(t *testing.T) {
	for board, other := range map[string]string{"cronos": "arm-checkers618", "checkers": "arm-cronos618"} {
		s := testSigner(t)
		g := show(t, board)
		tree := showSystem(t, other, testRelease, testBuild)
		before := snapshot(t, g.p)
		// Published under this board's key, so that only what is in the system gives it away.
		key := g.p.Screen.RootfsKey
		m, sig := s.show(t, key, tree)
		if _, err := g.Take(m, sig, bytes.NewReader(tree)); !errors.Is(err, errBoard) {
			t.Errorf("%s took a system of %s: %v", board, other, err)
		}
		unchanged(t, board, before, snapshot(t, g.p))
	}
}

func testSigner2(t *testing.T) signer {
	t.Helper()
	was := releaseKey
	s := testSigner(t)
	releaseKey = was
	return s
}

// A power cut before any write of an install leaves a system that starts: the one that was fine, as it was.
func TestShowPowerCut(t *testing.T) {
	s := testSigner(t)
	tree := showSystem(t, "arm-athena", "", "")
	m, sig := s.show(t, "arm-athena", tree)
	for cut := 0; ; cut++ {
		g := show(t, "athena")
		fw, err := g.Take(m, sig, bytes.NewReader(tree))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		g.fault = func(string, int) (int, error) {
			if n++; n > cut {
				return 0, errors.New("power cut") // and nothing is written from here on
			}
			return 0, nil
		}
		_, err = g.Install(context.Background(), fw)
		slots, serr := Slots(g.p)
		if serr != nil {
			t.Fatal(serr)
		}
		got := snapshot(t, g.p)
		at := func(f string) string { return got[filepath.Join(g.p.Store, f)] }
		if at("slots/a/usr/local/bin/techo5") != "old a\n" || at("slots/a.state") != "good\n" {
			t.Fatalf("cut %d: the good system was touched", cut)
		}
		for _, x := range slots {
			if x.Name == "b" && (x.State == "good" || strings.HasPrefix(x.State, "trial")) {
				old := at("slots/b/usr/local/bin/techo5") == "old b\n"
				whole := at("slots/b/usr/local/bin/techo5") == "new techo5" && at("slots/b/etc/inittab") == "tab"
				if !old && !whole {
					t.Fatalf("cut %d: a half system may be started (%s)", cut, x.State)
				}
			}
		}
		if act := strings.TrimSpace(at("active")); act == "b" && slots[1].State == "none" {
			t.Fatalf("cut %d: active names a slot without a state", cut)
		}
		if err == nil {
			if cut < 4 {
				t.Fatalf("only %d writes to cut at", cut)
			}
			return
		}
	}
}

func TestShowNoRoom(t *testing.T) {
	was := freeAt
	t.Cleanup(func() { freeAt = was })
	s := testSigner(t)
	g := show(t, "athena")
	tree := showSystem(t, "arm-athena", "", "")
	m, sig := s.show(t, "arm-athena", tree)
	fw, err := g.Take(m, sig, bytes.NewReader(tree))
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, g.p)
	freeAt = func(string) int64 { return 0 }
	if _, err := g.Install(context.Background(), fw); !errors.Is(err, errRoom) {
		t.Errorf("a full store: %v", err)
	}
	unchanged(t, "a full store", before, snapshot(t, g.p))
	if _, err := g.Take(m, sig, bytes.NewReader(tree)); !errors.Is(err, errRoom) {
		t.Errorf("an upload onto a full store: %v", err)
	}
}

func TestShowBackToTheSystem(t *testing.T) {
	g := show(t, "athena")
	var modes []bool
	g.p.Screen.Remount = func(rw bool) error { modes = append(modes, rw); return nil }
	put(t, filepath.Join(g.p.Store, rescueMarker), nil)
	if err := g.Again(); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(g.p.Store, rescueMarker)) {
		t.Error("the marker stayed")
	}
	if len(modes) != 2 || !modes[0] || modes[1] {
		t.Errorf("the store was remounted %v", modes)
	}
	for _, n := range []string{"a", "b"} {
		put(t, filepath.Join(g.p.Store, "slots", n+".state"), []byte("trial 0\n"))
	}
	put(t, filepath.Join(g.p.Store, rescueMarker), nil)
	if err := g.Again(); err == nil || !exists(filepath.Join(g.p.Store, rescueMarker)) {
		t.Error("sent back with no system that would be started")
	}
	outer := g.Writable()
	inner := g.Writable()
	modes = nil
	inner()
	inner()
	if len(modes) != 0 {
		t.Errorf("read-only again while still written: %v", modes)
	}
	outer()
}

func TestShowPageSaysWhatAShowHas(t *testing.T) {
	g := show(t, "athena")
	p := g.p
	if why := Why(p); why != ReasonAsked {
		t.Errorf("Why = %q", why)
	}
	v := &view{screen: true}
	if text := v.t("approve_text"); !strings.Contains(text, "volume") {
		t.Errorf("a Show's page names the action button: %s", text)
	}
	v.screen = false
	if text := v.t("approve_text"); !strings.Contains(text, "action button") {
		t.Errorf("the Dot's page changed: %s", text)
	}
}
